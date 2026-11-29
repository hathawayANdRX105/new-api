package channel

// Priority-tier weighted-random route-unit selection: the simple priority +
// weight scheduling restored over route units, replacing the retired P2C duel
// and the EWMA×weight×share-deficit scorer.
//
// 1. 调用方已过滤 disabled、excluded 与 Advanced Custom 路径不匹配的候选；
// 2. 健康状态继续把守准入：冷却中 / 硬禁用的单元不可选（沿用
//    settledUnitState 的同一套语义，健康总开关关闭时仅剩显式硬禁用）；全池
//    不可选返回 nil，由 relay 的 failover 预算循环通过
//    MinCooldownRemainingForModel 等待冷却到期；
// 3. 可选池按渠道优先级分层层选：层级降序排列，retry 是层索引（越界时
//    夹取到最低层）——retry=0 永远先打最高层，重试沿层级下探；
// 4. 层内按 routingBaseWeight(static_weight) 一次累积加权随机：权重 0 的
//    单元仍以最小份额可选，不会整层塌缩。
//
// 刻意删去的部分：似然（时延×健康×并发）、explore rate、slow-start ramp
// 折减都不再参与抽样——这就是"优先级+权重"的本意：长期分布完全由运营者
// 配置决定，健康状态只决定单元是否在场。EWMA / ramp / MinScoreFloor 仍由
// 健康状态机维护，支撑自动冷却与恢复、管理端健康视图（scoreCandidates）
// 与管理端单元召回（ForceRecallUnit）。

import (
	"math/rand/v2"
	"sort"
	"time"
)

// routeHealthKey is one candidate's health-table key under the requested
// alias. (The package's routeUnitKey type is the route-row diff key; this
// is the selector-side health identity.)
func routeHealthKey(c routeCandidate, alias string) RouteKey {
	return RouteKey{ChannelId: c.channelId, KeyIndex: c.keyIndex, Model: alias}
}

// selectByPriorityWeight picks one candidate from the pre-status-filtered
// pool: cooling / hard-disabled units drop out, the surviving pool is tiered
// by channel priority (descending), and retry indexes the tier — clamped to
// the lowest tier so excess retries keep serving instead of failing. Inside
// the target tier one cumulative weighted draw over routingBaseWeight decides
// the winner.
//
// now comes from the package clock var so tests can pin it; nil rnd takes
// the goroutine-safe math/rand/v2 global source.
func selectByPriorityWeight(candidates []routeCandidate, alias string, retry int, now time.Time, rnd *rand.Rand) *routeCandidate {
	if len(candidates) == 0 {
		return nil
	}
	nowMs := now.UnixMilli()

	eligible := make([]routeCandidate, 0, len(candidates))
	for _, c := range candidates {
		st := settledUnitState(routeHealthKey(c, alias), nowMs)
		if !st.TerminalDisabled && !st.IsCooling(nowMs) {
			eligible = append(eligible, c)
		}
	}
	if len(eligible) == 0 {
		return nil
	}

	// Distinct priority tiers, descending. retry selects the tier: attempt 0
	// starts at the top, every retry descends one tier, and past the last
	// tier the clamp keeps the lowest one serving.
	tiers := distinctPrioritiesDescending(eligible)
	if retry >= len(tiers) {
		retry = len(tiers) - 1
	}
	if retry < 0 {
		retry = 0
	}
	target := tiers[retry]

	// Weighted draw inside the tier. routingBaseWeight is strictly positive
	// (weight 0 stays selectable at the lowest share), so the total is
	// always positive and the draw cannot stall.
	type tierMember struct {
		candidate routeCandidate
		weight    uint
	}
	pool := make([]tierMember, 0, len(eligible))
	var total uint
	for _, c := range eligible {
		if c.priority != target {
			continue
		}
		w := routingBaseWeight(c.staticWeight)
		pool = append(pool, tierMember{candidate: c, weight: w})
		total += w
	}

	draw := uniform01(rnd) * float64(total)
	for i := range pool {
		draw -= float64(pool[i].weight)
		if draw < 0 {
			return &pool[i].candidate
		}
	}
	return &pool[len(pool)-1].candidate
}

// distinctPrioritiesDescending collects the unique channel priorities of the
// pool, highest first. Pool order is stable, so equal-priority candidates
// keep their relative order inside a tier.
func distinctPrioritiesDescending(candidates []routeCandidate) []int64 {
	seen := make(map[int64]struct{}, 4)
	tiers := make([]int64, 0, 4)
	for _, c := range candidates {
		if _, ok := seen[c.priority]; !ok {
			seen[c.priority] = struct{}{}
			tiers = append(tiers, c.priority)
		}
	}
	sort.Slice(tiers, func(i, j int) bool { return tiers[i] > tiers[j] })
	return tiers
}

// uniform01 draws one U(0,1) float: the injected source when deterministic
// tests provide one, the goroutine-safe global source otherwise.
func uniform01(rnd *rand.Rand) float64 {
	if rnd != nil {
		return rnd.Float64()
	}
	return rand.Float64()
}

package channel

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/internal/catalog/routestats"
	"github.com/QuantumNous/new-api/internal/common/dbx"
)

// withRouteStats installs a route stats config for one test and restores the
// previous one, so a window size or floor set here cannot leak into a sibling.
// Route state and share windows are cleared on both sides: EWMA samples are
// process-global, and a leftover sample would silently move another test's share.
func withRouteStats(t *testing.T, mutate func(cfg *routestats.RouteStatsSetting)) {
	t.Helper()
	previous := routestats.GetRouteStatsSetting()
	cfg := routestats.DefaultRouteStatsSetting()
	if mutate != nil {
		mutate(cfg)
	}
	routestats.Reset()
	routestats.ResetShares()
	routestats.SetRouteStatsSetting(cfg)
	t.Cleanup(func() {
		routestats.SetRouteStatsSetting(previous)
		routestats.Reset()
		routestats.ResetShares()
	})
}

// observeQuality drives a route handle to a known quality by feeding it explicit
// observations. It is the only honest way to test the wiring: reaching into the
// EWMA state would prove the test can write a float, not that selection reads it.
//
// successRate is applied as a first observation (the EWMA seeds to its first
// sample), and ttftMs/tps are applied the same way. Extra success samples top the
// count past MinSamples so ComputeQuality stops returning neutral 1.0.
func observeQuality(t *testing.T, key routestats.RouteKey, successRate, ttftMs, tps float64, samples int) {
	t.Helper()
	h := routestats.GetOrCreateHandle(key)
	require.NotNil(t, h)
	if ttftMs > 0 {
		h.ObserveTTFT(ttftMs)
	}
	if tps > 0 {
		h.ObserveTPS(tps)
	}
	for range samples {
		h.ObserveSuccess(successRate)
	}
}

func routeStatsKey(alias, upstream string, channelID int) routestats.RouteKey {
	return routestats.RouteKey{
		PublicModelAlias: alias,
		ChannelID:        channelID,
		KeyIndex:         0,
		UpstreamModel:    upstream,
	}
}

// drawShares runs the real selector n times against a deterministic source and
// returns the hit count per channel.
func drawShares(t *testing.T, group, alias string, n int, seed uint64) map[int]int {
	t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 0x9E3779B9))
	counts := map[int]int{}
	for range n {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}
	return counts
}

// ---- W1: static weight baseline ----

// TestScoreW1StaticWeightBaseline is W1.1: with equal quality and health, traffic
// must land on the configured static-weight split and nothing else — both
// candidates share one priority tier, so the in-tier weighted draw keeps the
// share at the routingBaseWeight split (the +1 selectable floor makes 20:80
// read 21:81, well inside the tolerance).
func TestScoreW1StaticWeightBaseline(t *testing.T) {
	const group, alias = "w1-group", "w1-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	chLight := testRouteChannel(7101, false, []string{"sk-l"}, nil)
	chHeavy := testRouteChannel(7102, false, []string{"sk-h"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{chLight, chHeavy}, group, alias, []ChannelModelRoute{
		testRoute(1, 7101, 0, alias, "up-light", 20),
		testRoute(2, 7102, 0, alias, "up-heavy", 80),
	})
	defer cleanup()

	const draws = 10000
	counts := drawShares(t, group, alias, draws, 0x5EED)

	// routingBaseWeight(20):routingBaseWeight(80) = 21:81.
	assert.InDelta(t, 2100, counts[7101], 150,
		"weight 20 vs 80 must yield ~21%% under priority-weight, got %.2f%%", 100*float64(counts[7101])/float64(draws))
	assert.InDelta(t, 7900, counts[7102], 150,
		"weight 20 vs 80 must yield ~79%% under priority-weight, got %.2f%%", 100*float64(counts[7102])/float64(draws))
}

// TestScoreW1ZeroTotalWeight is W1.2: an all-zero-weight pool must stay usable.
// routingBaseWeight floors every weight at 1, so the pool remains equiprobable
// instead of collapsing.
func TestScoreW1ZeroTotalWeight(t *testing.T) {
	const group, alias = "w1z-group", "w1z-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	chA := testRouteChannel(7111, false, []string{"sk-a"}, nil)
	chB := testRouteChannel(7112, false, []string{"sk-b"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 7111, 0, alias, "up-a", 0),
		testRoute(2, 7112, 0, alias, "up-b", 0),
	})
	defer cleanup()

	counts := drawShares(t, group, alias, 2000, 0xC0FFEE)
	assert.InDelta(t, 1000, counts[7111], 120, "zero-weight routes must be equiprobable")
	assert.InDelta(t, 1000, counts[7112], 120, "zero-weight routes must be equiprobable")
}

// TestScoreW1SingleCandidateShortCircuit is W1.3: a lone candidate is returned
// regardless of its health state. With nothing to compete against, the draw is
// vacuous, so a degraded or brand-new sole provider must not be starved out.
func TestScoreW1SingleCandidateShortCircuit(t *testing.T) {
	const group, alias = "w1s-group", "w1s-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	ch := testRouteChannel(7121, false, []string{"sk-only"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, []ChannelModelRoute{
		testRoute(1, 7121, 0, alias, "up-only", 100),
	})
	defer cleanup()

	counts := drawShares(t, group, alias, 50, 0xBEEF)
	assert.Equal(t, 50, counts[7121], "the only candidate must always be served")
}

// ---- W3: health multiplier and correction ----

// TestScoreW3DisabledRouteScoresZero is W3.3: terminal-disabled is the one
// state that removes a route from the pool — the priority-weight selector's
// eligibility gate drops it, and no fallback path resurrects it.
func TestScoreW3DisabledRouteScoresZero(t *testing.T) {
	const group, alias = "w3d-group", "w3d-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	chA := testRouteChannel(7301, false, []string{"sk-a"}, nil)
	chB := testRouteChannel(7302, false, []string{"sk-b"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 7301, 0, alias, "up-a", 100),
		testRoute(2, 7302, 0, alias, "up-b", 100),
	})
	defer cleanup()

	require.NoError(t, DisableUnit(RouteKey{ChannelId: 7302, KeyIndex: 0, Model: alias}, time.Now()))

	counts := drawShares(t, group, alias, 300, 0xDEAD)
	assert.Zero(t, counts[7302], "a disabled route must never be selected")
	assert.Equal(t, 300, counts[7301])
}

// TestScoreW3CooledRouteRecoversAfterWindow pins the recovery path: a unit that
// trips a failure cooldown is excluded while the window is open, and re-enters
// the pool once the window closes. The clock is injected so the test is
// deterministic without a real-time sleep.
func TestScoreW3CooledRouteRecoversAfterWindow(t *testing.T) {
	const group, alias = "w3c-group", "w3c-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	chA := testRouteChannel(7311, false, []string{"sk-a"}, nil)
	chB := testRouteChannel(7312, false, []string{"sk-b"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 7311, 0, alias, "up-a", 100),
		testRoute(2, 7312, 0, alias, "up-b", 100),
	})
	defer cleanup()

	cfg := DefaultUnitHealthSetting()
	cfg.CooldownBaseMs = 100
	withUnitHealthSetting(t, cfg)

	// Injected clock: the selector and every reader pull now from here.
	base := time.Unix(0, 0)
	advanceMs := 0.0
	prevNow := ChannelHealthNow
	ChannelHealthNow = func() time.Time {
		return base.Add(time.Duration(advanceMs * float64(time.Millisecond)))
	}
	t.Cleanup(func() { ChannelHealthNow = prevNow })

	key := RouteKey{ChannelId: 7312, KeyIndex: 0, Model: alias}
	// t=0: trip the failure cooldown (bottom rung = 100ms).
	require.NoError(t, ReportOutcome(key, UnitFatal, 0, 0, base))

	// While the window is open the unit is excluded: the healthy peer takes
	// every draw.
	counts := drawShares(t, group, alias, 400, 0xFEED)
	assert.Zero(t, counts[7312], "a cooling unit is excluded until its window closes")
	assert.Equal(t, 400, counts[7311])

	// After the 100ms window the unit re-enters the pool (at its slow-start
	// ramp prior) and both serve again.
	advanceMs = 1000
	counts = map[int]int{}
	rnd := rand.New(rand.NewPCG(0xFEED, 0x9E3779B9))
	for range 400 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}
	assert.Positive(t, counts[7312], "a recovered unit must be selectable again")
	assert.Positive(t, counts[7311], "the healthy peer keeps serving")
}

// TestScoreW3SignalsDoNotDoublePenalise is W3.2: one failure must move the two
// signals independently, and neither may reach into the other's range. The
// routestats quality is bounded below by its floor and cannot eject; the unit
// health score can reach zero and is the only thing that may exclude a unit
// from the selection pool.
func TestScoreW3SignalsDoNotDoublePenalise(t *testing.T) {
	const group, alias = "w3s-group", "w3s-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	ch := testRouteChannel(7321, false, []string{"sk-a"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{ch}, group, alias, []ChannelModelRoute{
		testRoute(1, 7321, 0, alias, "up-a", 100),
	})
	defer cleanup()

	key := RouteKey{ChannelId: 7321, KeyIndex: 0, Model: alias}
	statsKey := routeStatsKey(alias, "up-a", 7321)

	// Soft signal only: 30 failed observations.
	observeQuality(t, statsKey, 0.0, 120000, 0, 30)
	assert.InDelta(t, 0.5, routestats.GetOrCreateHandle(statsKey).Quality().Quality, 1e-9,
		"quality bottoms out at its floor no matter how many failures arrive")
	assert.Equal(t, 1.0, UnitHealthScore(key, time.Now()),
		"routestats observations must not move the unit state machine")

	// Hard signal only: one outcome trip.
	require.NoError(t, ReportOutcome(key, UnitFatal, 0, 0, time.Now()))
	assert.Less(t, UnitHealthScore(key, time.Now()), 1.0,
		"the unit state machine cools independently of the quality signal")
	assert.InDelta(t, 0.5, routestats.GetOrCreateHandle(statsKey).Quality().Quality, 1e-9,
		"a state transition must not additionally move quality")
}

// TestScoreW3AllZeroCandidatesYieldNoRoute pins the other degradation edge:
// when every candidate is terminal-disabled there is nothing to serve and no
// live cooldown window to recall — selection must say so rather than
// returning an arbitrary route.
func TestScoreW3AllZeroCandidatesYieldNoRoute(t *testing.T) {
	const group, alias = "w3z-group", "w3z-model"
	withRouteStats(t, nil)
	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	chA := testRouteChannel(7341, false, []string{"sk-a"}, nil)
	chB := testRouteChannel(7342, false, []string{"sk-b"}, nil)
	cleanup := withRouteUnitFixture(t, []*Channel{chA, chB}, group, alias, []ChannelModelRoute{
		testRoute(1, 7341, 0, alias, "up-a", 100),
		testRoute(2, 7342, 0, alias, "up-b", 100),
	})
	defer cleanup()

	now := time.Now()
	require.NoError(t, DisableUnit(RouteKey{ChannelId: 7341, KeyIndex: 0, Model: alias}, now))
	require.NoError(t, DisableUnit(RouteKey{ChannelId: 7342, KeyIndex: 0, Model: alias}, now))

	selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rand.New(rand.NewPCG(3, 4)))
	require.NoError(t, err)
	assert.Nil(t, selected, "a fully disabled pool must yield no route, not a fallback pick")
}

// ---- W5: correction observability through selection ----

// TestRouteUnitViewIsNotMultipliedByGroups pins the contract that replaced the
// old per-group scoping: a channel serving one alias across several groups has
// exactly ONE route unit, not one per group.
//
// The previous schema keyed route units by group, so this channel produced two
// identical-looking rows — same channel, same key index, same upstream model —
// each with its own weight to tune and its own EWMA stream to warm up. That is
// what made the admin list read as duplicated and let a tuning pass update five
// of six siblings. Group governs which aliases a user may reach, not how traffic
// is split inside an alias, so it must not appear in the route unit's identity.
func TestRouteUnitViewIsNotMultipliedByGroups(t *testing.T) {
	cleanupDB := withRouteDB(t)
	defer cleanupDB()
	withRouteStats(t, nil)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	const alias = "shared-model"
	ch := makeSingleKeyChannel(1, alias, "default,vip", nil)
	ch.Name = "dual-group"
	require.NoError(t, dbx.DB.Create(ch).Error)
	require.NoError(t, SeedChannelModelRoutes())

	views, err := GetRouteUnitViewsByAlias(alias)
	require.NoError(t, err)
	require.Len(t, views, 1,
		"a channel in two groups is still one scheduling unit; per-group rows are what made the list look duplicated")

	v := views[0]
	assert.InDelta(t, 1.0, v.ExpectedShare, 0.0001,
		"the sole route unit of the alias is entitled to all of it")

	// One unit means one EWMA stream: samples from either group land on it.
	observeQuality(t, routeStatsKey(alias, alias, 1), 1.0, 4000, 20, 8)
	pool := routestats.PoolKey{PublicModelAlias: alias}
	route := routestats.RouteID{ChannelID: 1, KeyIndex: 0, UpstreamModel: alias}
	cfg := routestats.GetRouteStatsSetting()
	for range 3 {
		routestats.RecordSelection(pool, route, map[routestats.RouteID]float64{route: 1.0}, cfg)
	}

	views, err = GetRouteUnitViewsByAlias(alias)
	require.NoError(t, err)
	require.Len(t, views, 1)
	v = views[0]

	assert.InDelta(t, 0.875, v.EwmaQuality, 0.01,
		"observations from any group accumulate on the single unit")
	assert.Equal(t, 3, v.ShareOpportunities,
		"the unit owns one window, so its history is not split per group")
	assert.Equal(t, 3, v.ShareSelections)
	assert.InDelta(t, v.BaseWeight*v.EwmaQuality*v.HealthMultiplier*v.ShareCorrection, v.FinalScore, 1e-9,
		"final score must be the product of the reported factors")
}

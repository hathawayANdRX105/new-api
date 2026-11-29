package channel

// End-to-end selection-chain coverage for the priority + weight scheduler:
// the full path a relay request walks — exclusion-aware selection, retry-driven
// priority-tier descent, failure outcomes arming unit cooldowns, cooldown
// expiry recovering the unit, and the failover loop's wait-budget probe —
// driven through the same public entry points handle_relay.go uses.

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// selectChainFixture wires two priority tiers over one (group, alias): chTop
// at priority 10 and chBottom at priority 0, each with one single-key route.
// The unit-health DB and clock are installed so ReportOutcome and the
// cooldown ladder behave deterministically.
type selectChainFixture struct {
	group    string
	alias    string
	chTop    *Channel
	chBottom *Channel
}

func newSelectChainFixture(t *testing.T) *selectChainFixture {
	t.Helper()
	const group, alias = "chain-group", "chain-model"

	chTop := testRouteChannelAtPriority(8801, 10, []string{"sk-top"})
	chBottom := testRouteChannelAtPriority(8802, 0, []string{"sk-bottom"})
	cleanup := withRouteUnitFixture(t, []*Channel{chTop, chBottom}, group, alias, []ChannelModelRoute{
		testRoute(1, 8801, 0, alias, "up-top", 100),
		testRoute(2, 8802, 0, alias, "up-bottom", 100),
	})
	t.Cleanup(cleanup)

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)

	// Freeze the clock so cooldown windows are exact; tests advance it by
	// mutating the variable through withSelectChainClock.
	return &selectChainFixture{group: group, alias: alias, chTop: chTop, chBottom: chBottom}
}

// withSelectChainClock pins ChannelHealthNow to base and returns a mutator that
// advances it; the original clock is restored on cleanup.
func withSelectChainClock(t *testing.T, base time.Time) func(advance time.Duration) {
	t.Helper()
	prev := ChannelHealthNow
	current := base
	ChannelHealthNow = func() time.Time { return current }
	t.Cleanup(func() { ChannelHealthNow = prev })
	return func(advance time.Duration) { current = current.Add(advance) }
}

// selectOnce runs one selection attempt at the given retry with the given
// exclusions and asserts a route came back.
func selectOnce(t *testing.T, f *selectChainFixture, retry int, exclude map[RouteKey]bool) *SelectedRoute {
	t.Helper()
	selected, err := SelectRouteUnit(f.group, f.alias, "", retry, exclude, 0, nil)
	require.NoError(t, err)
	require.NotNil(t, selected)
	return selected
}

func TestSelectChain_SuccessServesTopTier(t *testing.T) {
	f := newSelectChainFixture(t)
	base := time.Unix(1_700_000_000, 0)
	withSelectChainClock(t, base)

	// Retry 0 must always open on the top tier, regardless of draw sequence.
	for range 5 {
		selected := selectOnce(t, f, 0, nil)
		assert.Equal(t, f.chTop.Id, selected.ChannelId, "retry 0 opens on the top tier")
		assert.Equal(t, f.alias, selected.Alias)
		assert.NotNil(t, selected.StatsHandle, "served routes carry a stats handle")
	}
}

func TestSelectChain_RetryDescendsToFallbackTier(t *testing.T) {
	f := newSelectChainFixture(t)
	base := time.Unix(1_700_000_000, 0)
	withSelectChainClock(t, base)

	// Attempt 0: top tier. Attempt 1: exclusion set holds the failed top route
	// (mono's mark_tried) and the retry counter drops one tier.
	exclude := map[RouteKey]bool{{ChannelId: f.chTop.Id, KeyIndex: 0, Model: f.alias}: true}
	selected := selectOnce(t, f, 1, exclude)
	assert.Equal(t, f.chBottom.Id, selected.ChannelId,
		"retry 1 with the top route failed must serve the bottom tier")

	// Same retry with no exclusion still descends: the tier index is the
	// retry counter, not the exclusion state.
	selected = selectOnce(t, f, 1, nil)
	assert.Equal(t, f.chBottom.Id, selected.ChannelId)
}

func TestSelectChain_FailedUnitCoolsOutOfPoolAndRecovers(t *testing.T) {
	f := newSelectChainFixture(t)
	cfg := DefaultUnitHealthSetting()
	cfg.CooldownBaseMs = 30_000 // deterministic 30s first-rung window
	withUnitHealthSetting(t, cfg)
	advance := withSelectChainClock(t, time.Unix(1_700_000_000, 0))

	topKey := RouteKey{ChannelId: f.chTop.Id, KeyIndex: 0, Model: f.alias}

	// The attempt fails: the relay loop's ReportOutcome arms the unit cooldown.
	require.NoError(t, ReportOutcome(topKey, UnitFatal, 0, 0, ChannelHealthNow()))
	require.False(t, IsUnitSelectable(topKey, ChannelHealthNow()))

	// With the top unit cooling, the pool's tier recomputes over the healthy
	// units, so retry 0 serves the bottom tier instead of wedging the model.
	for range 5 {
		selected := selectOnce(t, f, 0, nil)
		assert.Equal(t, f.chBottom.Id, selected.ChannelId,
			"a cooling top-tier unit must fall through to the next tier at retry 0")
	}

	// Once the window expires the unit is selectable again and reclaims its tier.
	advance(31 * time.Second)
	require.True(t, IsUnitSelectable(topKey, ChannelHealthNow()))
	selected := selectOnce(t, f, 0, nil)
	assert.Equal(t, f.chTop.Id, selected.ChannelId, "a recovered unit reclaims its tier")
}

func TestSelectChain_AllUnitsCoolingYieldsNoRoute(t *testing.T) {
	f := newSelectChainFixture(t)
	withUnitHealthSetting(t, DefaultUnitHealthSetting())
	withSelectChainClock(t, time.Unix(1_700_000_000, 0))

	// Both units fail hard: nothing is selectable, at any retry.
	for _, ch := range []*Channel{f.chTop, f.chBottom} {
		key := RouteKey{ChannelId: ch.Id, KeyIndex: 0, Model: f.alias}
		require.NoError(t, ReportOutcome(key, UnitFatal, 0, 0, ChannelHealthNow()))
	}
	for _, retry := range []int{0, 1, 5} {
		selected, err := SelectRouteUnit(f.group, f.alias, "", retry, nil, 0, nil)
		require.NoError(t, err)
		assert.Nil(t, selected,
			"an all-cooling pool must yield no route so the failover loop can wait it out")
	}
}

func TestSelectChain_FailoverProbeMeasuresShortestCooldown(t *testing.T) {
	f := newSelectChainFixture(t)

	// Top fails now, bottom fails 10s later. The ladder caps the first failure
	// at CooldownBaseMs, so give the windows room to differ: base 60s, max 90s
	// puts rung 0 at 60s; after the 10s gap the bottom unit (a fresh streak)
	// also gets 60s — equal, not shorter. Stagger the STREAK instead: one prior
	// failure on the top unit pushes it up the ladder, so its window is longer
	// than the bottom unit's fresh 60s.
	cfg := DefaultUnitHealthSetting()
	cfg.CooldownBaseMs = 60_000
	cfg.CooldownMaxMs = 90_000
	withUnitHealthSetting(t, cfg)
	advance := withSelectChainClock(t, time.Unix(1_700_000_000, 0))

	topKey := RouteKey{ChannelId: f.chTop.Id, KeyIndex: 0, Model: f.alias}
	bottomKey := RouteKey{ChannelId: f.chBottom.Id, KeyIndex: 0, Model: f.alias}

	// The top unit already carries one failure episode: its next fatal lands on
	// ladder rung 1, a longer window than the bottom unit's fresh rung 0.
	require.NoError(t, ReportOutcome(topKey, UnitFatal, 0, 0, ChannelHealthNow()))
	advance(time.Duration(cfg.CooldownBaseMs) + time.Second) // settle the first window out
	require.NoError(t, ReportOutcome(topKey, UnitFatal, 0, 0, ChannelHealthNow()))
	topRemaining := CoolingRemainingMs(topKey, ChannelHealthNow())
	require.Positive(t, topRemaining)

	require.NoError(t, ReportOutcome(bottomKey, UnitFatal, 0, 0, ChannelHealthNow()))
	bottomRemaining := CoolingRemainingMs(bottomKey, ChannelHealthNow())
	require.Positive(t, bottomRemaining)
	require.Greater(t, topRemaining, bottomRemaining,
		"the escalated top unit carries the longer window")

	// The probe reports the shortest live cooldown among eligible units.
	remaining := MinCooldownRemainingForModel(f.group, f.alias, nil, ChannelHealthNow())
	assert.Equal(t, bottomRemaining, remaining,
		"the probe must report the shortest live cooldown among eligible units")

	// Excluding the bottom unit pushes the probe to the top unit's window.
	remaining = MinCooldownRemainingForModel(f.group, f.alias,
		map[RouteKey]bool{bottomKey: true}, ChannelHealthNow())
	assert.Equal(t, topRemaining, remaining)
}

func TestSelectChain_WeightSplitFollowsStaticWeight(t *testing.T) {
	const group, alias = "chainw-group", "chainw-model"
	heavy := testRouteChannelAtPriority(8811, 5, []string{"sk-heavy"})
	light := testRouteChannelAtPriority(8812, 5, []string{"sk-light"})
	cleanup := withRouteUnitFixture(t, []*Channel{heavy, light}, group, alias, []ChannelModelRoute{
		testRoute(1, 8811, 0, alias, "up-heavy", 300),
		testRoute(2, 8812, 0, alias, "up-light", 100),
	})
	defer cleanup()

	withUnitHealthDB(t)
	ClearUnitHealthCache()
	t.Cleanup(ClearUnitHealthCache)
	withSelectChainClock(t, time.Unix(1_700_000_000, 0))

	// Deterministic seed: identical runs must produce identical sequences.
	run := func() []int {
		rnd := rand.New(rand.NewPCG(0xABCD, 3))
		ids := make([]int, 0, 200)
		for range 200 {
			selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
			require.NoError(t, err)
			require.NotNil(t, selected)
			ids = append(ids, selected.ChannelId)
		}
		return ids
	}
	assert.Equal(t, run(), run(), "same seed must reproduce the sequence")

	counts := map[int]int{}
	rnd := rand.New(rand.NewPCG(0xABCD, 3))
	for range 4000 {
		selected, err := SelectRouteUnit(group, alias, "", 0, nil, 0, rnd)
		require.NoError(t, err)
		require.NotNil(t, selected)
		counts[selected.ChannelId]++
	}
	// routingBaseWeight(300):routingBaseWeight(100) = 301:101 ≈ 74.9%:25.1%.
	assert.InDelta(t, 4000*301/402, counts[8811], 200,
		"weight 300 takes ~75%% of the tier, got %d", counts[8811])
}

func TestSelectChain_ExclusionRedirectsAcrossTiers(t *testing.T) {
	f := newSelectChainFixture(t)
	withUnitHealthSetting(t, DefaultUnitHealthSetting())
	withSelectChainClock(t, time.Unix(1_700_000_000, 0))

	// retry=0 targets the top tier; excluding the top route empties that tier,
	// so the clamp keeps serving from the recomputed pool (the bottom tier).
	exclude := map[RouteKey]bool{{ChannelId: f.chTop.Id, KeyIndex: 0, Model: f.alias}: true}
	selected := selectOnce(t, f, 0, exclude)
	assert.Equal(t, f.chBottom.Id, selected.ChannelId,
		"an excluded top route must not wedge retry 0: the bottom tier serves")

	// Excluding everything yields no route: the terminal no-candidate arm.
	exclude[RouteKey{ChannelId: f.chBottom.Id, KeyIndex: 0, Model: f.alias}] = true
	selected2, err := SelectRouteUnit(f.group, f.alias, "", 0, exclude, 0, nil)
	require.NoError(t, err)
	assert.Nil(t, selected2)
}

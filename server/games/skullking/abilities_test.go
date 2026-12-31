package skullking

import (
	"encoding/json"
	"testing"

	"github.com/manovaspace/gub/server/core/game"
)

func intPtr(v int) *int { return &v }

func newAbilityTestState(t *testing.T, pirate PirateID, handSize int, trickIdx int) *MatchState {
	t.Helper()
	g := &SkullKingGame{}
	cfg := DefaultConfig(3)
	cfg.RoundsSchema = []int{handSize}
	cfg.Artifacts.PirateAbilities = true
	raw, _ := json.Marshal(cfg)
	stRaw, err := g.Setup(raw, 777, []int{0, 1, 2})
	if err != nil {
		t.Fatalf("setup with pirateAbilities=true failed: %v", err)
	}
	st := stRaw.(*MatchState)
	st.Phase = "playing"
	st.Bids = []*int{intPtr(1), intPtr(0), intPtr(0)}
	st.TrickLeaderIndex = 0
	st.CompletedTricks = make([]TrickResult, trickIdx)
	// Guarantee seat 0 wins the trick with the target pirate.
	st.Hands[0] = []Card{NewCard(CardDef{Kind: KindPirate, Pirate: pirate})}
	st.Hands[1] = []Card{NewCard(CardDef{Kind: KindEscape, Index: 1})}
	st.Hands[2] = []Card{NewCard(CardDef{Kind: KindEscape, Index: 2})}
	if handSize > 1 {
		st.Hands[0] = append(st.Hands[0], NewCard(CardDef{Kind: KindSuited, Suit: SuitGreen, Rank: 5}))
	}
	return st
}

func playFullTrick(t *testing.T, g *SkullKingGame, st *MatchState) []game.Event {
	t.Helper()
	var all []game.Event
	for seat := 0; seat < 3; seat++ {
		p, _ := json.Marshal(map[string]any{"cardId": st.Hands[seat][0].ID})
		cmd := game.Command{Type: "play_card", Payload: p}
		actor := game.Actor{Seat: seat, Role: game.RolePlayer}
		if err := g.Validate(st, actor, cmd); err != nil {
			t.Fatalf("validate seat %d: %v", seat, err)
		}
		evs, err := g.Apply(st, actor, cmd)
		if err != nil {
			t.Fatalf("apply seat %d: %v", seat, err)
		}
		all = append(all, evs...)
	}
	return all
}

func TestPirateAbilitiesRulesAndResolution(t *testing.T) {
	g := &SkullKingGame{}

	t.Run("non-harry blocked on final trick", func(t *testing.T) {
		st := newAbilityTestState(t, PirateRosie, 1, 0)
		playFullTrick(t, g, st)
		if st.Phase != "scoring" || st.PendingAbility != nil {
			t.Fatalf("expected scoring with no pending ability, got phase=%s pending=%+v", st.Phase, st.PendingAbility)
		}
	})

	t.Run("harry allowed on final trick adjusts scoring", func(t *testing.T) {
		st := newAbilityTestState(t, PirateHarry, 1, 0)
		st.Bids = []*int{intPtr(0), intPtr(0), intPtr(0)} // Seat 0 bid 0, will win 1 trick
		playFullTrick(t, g, st)
		if st.Phase != "ability" || st.PendingAbility == nil || st.PendingAbility.Pirate != PirateHarry {
			t.Fatalf("expected harry pending ability, got phase=%s pending=%+v", st.Phase, st.PendingAbility)
		}
		cmd := game.Command{Type: "resolve_ability", Payload: json.RawMessage(`{"type":"harry","delta":1}`)}
		if err := g.Validate(st, game.Actor{Seat: 1, Role: game.RolePlayer}, cmd); err != game.ErrUnauthorized {
			t.Fatalf("expected non-owner rejected, got %v", err)
		}
		if err := g.Validate(st, game.Actor{Seat: 0, Role: game.RoleHost}, cmd); err != nil {
			t.Fatalf("validate harry: %v", err)
		}
		if _, err := g.Apply(st, game.Actor{Seat: 0, Role: game.RoleHost}, cmd); err != nil {
			t.Fatalf("apply harry: %v", err)
		}
		if st.Phase != "scoring" {
			t.Fatalf("expected scoring after harry, got %s", st.Phase)
		}
		// Effective bid became 1, tricksWon=1 -> +20 points.
		if st.RoundScores[0] != 20 {
			t.Errorf("expected score 20 with harry +1, got %d", st.RoundScores[0])
		}
	})

	t.Run("rosie overrides next leader", func(t *testing.T) {
		st := newAbilityTestState(t, PirateRosie, 2, 0)
		playFullTrick(t, g, st)
		if st.Phase != "ability" {
			t.Fatalf("expected ability phase, got %s", st.Phase)
		}
		cmd := game.Command{Type: "resolve_ability", Payload: json.RawMessage(`{"type":"rosie","nextLeaderIndex":2}`)}
		if err := g.Validate(st, game.Actor{Seat: 0, Role: game.RolePlayer}, cmd); err != nil {
			t.Fatalf("validate rosie: %v", err)
		}
		if _, err := g.Apply(st, game.Actor{Seat: 0, Role: game.RolePlayer}, cmd); err != nil {
			t.Fatalf("apply rosie: %v", err)
		}
		if st.Phase != "playing" || st.TrickLeaderIndex != 2 {
			t.Errorf("expected playing with leader 2, got phase=%s leader=%d", st.Phase, st.TrickLeaderIndex)
		}
	})

	t.Run("bendt draws and discards without leaking cards in event", func(t *testing.T) {
		st := newAbilityTestState(t, PirateBendt, 2, 0)
		draw1, draw2 := st.Undealt[0].ID, st.Undealt[1].ID
		disc1 := st.Hands[0][1].ID
		payload, _ := json.Marshal(map[string]any{
			"type":           "bendt",
			"drawCardIds":    []string{draw1, draw2},
			"discardCardIds": []string{disc1, draw2},
		})
		playFullTrick(t, g, st)
		cmd := game.Command{Type: "resolve_ability", Payload: payload}
		if err := g.Validate(st, game.Actor{Seat: 0, Role: game.RolePlayer}, cmd); err != nil {
			t.Fatalf("validate bendt: %v", err)
		}
		evs, err := g.Apply(st, game.Actor{Seat: 0, Role: game.RolePlayer}, cmd)
		if err != nil {
			t.Fatalf("apply bendt: %v", err)
		}
		if len(st.Hands[0]) != 1 || st.Hands[0][0].ID != draw1 {
			t.Errorf("unexpected hand after bendt: %+v", st.Hands[0])
		}
		evMap := evs[0].Payload.(map[string]any)
		if _, leaked := evMap["drawCardIds"]; leaked {
			t.Errorf("bendt event leaked drawCardIds")
		}
	})

	t.Run("rascal records wager and juanita peeks privately", func(t *testing.T) {
		stR := newAbilityTestState(t, PirateRascal, 2, 0)
		playFullTrick(t, g, stR)
		rCmd := game.Command{Type: "resolve_ability", Payload: json.RawMessage(`{"type":"rascal","wager":20}`)}
		if err := g.Validate(stR, game.Actor{Seat: 0, Role: game.RolePlayer}, rCmd); err != nil {
			t.Fatalf("validate rascal: %v", err)
		}
		_, _ = g.Apply(stR, game.Actor{Seat: 0, Role: game.RolePlayer}, rCmd)
		if len(stR.RoundEvents[0]) != 1 || stR.RoundEvents[0][0].Wager != 20 {
			t.Errorf("expected rascal wager 20 event, got %+v", stR.RoundEvents[0])
		}

		stJ := newAbilityTestState(t, PirateJuanita, 2, 0)
		playFullTrick(t, g, stJ)
		jCmd := game.Command{Type: "resolve_ability", Payload: json.RawMessage(`{"type":"juanita"}`)}
		if err := g.Validate(stJ, game.Actor{Seat: 0, Role: game.RolePlayer}, jCmd); err != nil {
			t.Fatalf("validate juanita: %v", err)
		}
		_, _ = g.Apply(stJ, game.Actor{Seat: 0, Role: game.RolePlayer}, jCmd)
		v0, _ := g.View(stJ, game.Audience{Seat: 0, Role: game.RolePlayer})
		v1, _ := g.View(stJ, game.Audience{Seat: 1, Role: game.RolePlayer})
		if len(v0.(SkullKingView).PeekCards) == 0 {
			t.Errorf("juanita owner should see peekCards")
		}
		if len(v1.(SkullKingView).PeekCards) != 0 {
			t.Errorf("other players must not see peekCards")
		}
	})
}

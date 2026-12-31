package skullking

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/manovaspace/gub/server/core/game"
)

// AbilityResolutionPayload carries the player's choice when resolving a pending
// pirate ability. Only the fields for Type are consulted.
type AbilityResolutionPayload struct {
	Type            PirateID `json:"type"`
	NextLeaderIndex *int     `json:"nextLeaderIndex,omitempty"`
	DrawCardIDs     []string `json:"drawCardIds,omitempty"`
	DiscardCardIDs  []string `json:"discardCardIds,omitempty"`
	Wager           *int     `json:"wager,omitempty"`
	Delta           *int     `json:"delta,omitempty"`
}

func abilityRequired(pirate PirateID, enabled, isFinalTrick bool) bool {
	if !enabled {
		return false
	}
	if pirate == PirateHarry {
		return true
	}
	return !isFinalTrick
}

func winningPirate(play PlayedCard) (PirateID, bool) {
	if play.Card.Def.Kind == KindPirate && play.Card.Def.Pirate != "" {
		return play.Card.Def.Pirate, true
	}
	if play.Card.Def.Kind == KindTigress && play.TigressMode == TigressModePirate {
		return PirateRosie, true
	}
	return "", false
}

func maybeCreatePendingAbility(st *MatchState, winnerIndex int, trickIndex int, isFinalTrick bool) *PendingAbility {
	if !st.Config.Artifacts.PirateAbilities || winnerIndex < 0 || winnerIndex >= st.Config.PlayerCount {
		return nil
	}
	var winPlay *PlayedCard
	for i := range st.CurrentTrick {
		if st.CurrentTrick[i].PlayerIndex == winnerIndex {
			winPlay = &st.CurrentTrick[i]
			break
		}
	}
	if winPlay == nil {
		return nil
	}
	pirate, ok := winningPirate(*winPlay)
	if !ok || !abilityRequired(pirate, true, isFinalTrick) {
		return nil
	}
	return &PendingAbility{
		Pirate:       pirate,
		WinnerIndex:  winnerIndex,
		TrickIndex:   trickIndex,
		IsFinalTrick: isFinalTrick,
	}
}

func validateResolveAbility(st *MatchState, actor game.Actor, cmd game.Command) error {
	if st.Phase != "ability" || st.PendingAbility == nil {
		return errors.New("no ability pending")
	}
	if !actor.CanPlay() || actor.Seat != st.PendingAbility.WinnerIndex {
		return game.ErrUnauthorized
	}

	var p AbilityResolutionPayload
	if len(cmd.Payload) == 0 {
		return game.ErrInvalidCommand
	}
	if err := json.Unmarshal(cmd.Payload, &p); err != nil {
		return err
	}
	if p.Type != st.PendingAbility.Pirate {
		return fmt.Errorf("expected ability %q, got %q", st.PendingAbility.Pirate, p.Type)
	}

	switch p.Type {
	case PirateRosie:
		if p.NextLeaderIndex == nil || *p.NextLeaderIndex < 0 || *p.NextLeaderIndex >= st.Config.PlayerCount {
			return errors.New("nextLeaderIndex out of range")
		}
		return nil

	case PirateBendt:
		if len(p.DrawCardIDs) > 2 || len(p.DrawCardIDs) > len(st.Undealt) {
			return errors.New("invalid drawCardIds count")
		}
		if len(p.DiscardCardIDs) != len(p.DrawCardIDs) {
			return errors.New("discardCardIds length must match drawCardIds length")
		}
		undealtSet := make(map[string]int, len(st.Undealt))
		for _, c := range st.Undealt {
			undealtSet[c.ID]++
		}
		for _, id := range p.DrawCardIDs {
			if undealtSet[id] <= 0 {
				return fmt.Errorf("card %q not in undealt deck", id)
			}
			undealtSet[id]--
		}
		availSet := make(map[string]int, len(st.Hands[actor.Seat])+len(p.DrawCardIDs))
		for _, c := range st.Hands[actor.Seat] {
			availSet[c.ID]++
		}
		for _, id := range p.DrawCardIDs {
			availSet[id]++
		}
		for _, id := range p.DiscardCardIDs {
			if availSet[id] <= 0 {
				return fmt.Errorf("card %q not available to discard", id)
			}
			availSet[id]--
		}
		return nil

	case PirateRascal:
		if p.Wager == nil || (*p.Wager != 0 && *p.Wager != 10 && *p.Wager != 20) {
			return errors.New("rascal wager must be 0, 10, or 20")
		}
		return nil

	case PirateJuanita:
		return nil

	case PirateHarry:
		if p.Delta == nil || (*p.Delta != -1 && *p.Delta != 0 && *p.Delta != 1) {
			return errors.New("harry delta must be -1, 0, or 1")
		}
		return nil

	default:
		return game.ErrInvalidCommand
	}
}

func applyResolveAbility(st *MatchState, actor game.Actor, cmd game.Command) []game.Event {
	var p AbilityResolutionPayload
	_ = json.Unmarshal(cmd.Payload, &p)
	winner := st.PendingAbility.WinnerIndex

	switch p.Type {
	case PirateRosie:
		st.TrickLeaderIndex = *p.NextLeaderIndex

	case PirateBendt:
		hand := append([]Card(nil), st.Hands[winner]...)
		undealt := append([]Card(nil), st.Undealt...)
		for _, id := range p.DrawCardIDs {
			for i, c := range undealt {
				if c.ID == id {
					hand = append(hand, c)
					undealt = append(undealt[:i], undealt[i+1:]...)
					break
				}
			}
		}
		for _, id := range p.DiscardCardIDs {
			for i, c := range hand {
				if c.ID == id {
					undealt = append(undealt, c)
					hand = append(hand[:i], hand[i+1:]...)
					break
				}
			}
		}
		st.Hands[winner] = hand
		st.Undealt = undealt

	case PirateRascal:
		st.RoundEvents[winner] = append(st.RoundEvents[winner], RoundEvent{
			Type:       EventPirateAbility,
			OwnerIndex: winner,
			Pirate:     PirateRascal,
			Wager:      *p.Wager,
		})

	case PirateJuanita:
		w := winner
		st.JuanitaPeekPlayer = &w

	case PirateHarry:
		if len(st.HarryGiantBidDeltas) < st.Config.PlayerCount {
			grown := make([]*int, st.Config.PlayerCount)
			copy(grown, st.HarryGiantBidDeltas)
			st.HarryGiantBidDeltas = grown
		}
		if *p.Delta == 0 {
			st.HarryGiantBidDeltas[winner] = nil
		} else {
			d := *p.Delta
			st.HarryGiantBidDeltas[winner] = &d
		}
	}

	st.PendingAbility = nil
	st.Phase = "playing"

	evs := []game.Event{{
		Type:  "ability_resolved",
		Actor: actor,
		Payload: map[string]any{
			"pirate":      p.Type,
			"winnerIndex": winner,
		},
	}}

	if len(st.CompletedTricks) >= st.HandSize {
		evs = append(evs, enterScoringPhase(st))
	}
	return evs
}

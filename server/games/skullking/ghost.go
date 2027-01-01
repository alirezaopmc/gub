package skullking

import "github.com/manovaspace/gub/server/core/game"

// ghostSeat is the seat of Graybeard in two-player games. It never bids and
// never acts: it plays automatically when the rotation reaches it.
const ghostSeat = 2

// ghostTableSize is the number of seats in the trick rotation in two-player
// Graybeard games. A trick completes after this many cards.
const ghostTableSize = 3

// nextSeat returns the seat due to play next in the current trick.
//
// Normal games rotate over the player seats. In two-player Graybeard games the
// order is derived from the trick so far:
//   - an empty trick is led by TrickLeaderIndex;
//   - when a human leads, Graybeard plays second, right after the lead card;
//   - otherwise the lowest-seat human who has not played in this trick plays.
//     This covers Graybeard leading (Graybeard, seat 0, seat 1) and the
//     remaining human after Graybeard's second-place card.
func nextSeat(st *MatchState) int {
	if len(st.CurrentTrick) == 0 {
		return st.TrickLeaderIndex
	}
	if !st.Config.TwoPlayerGhost {
		last := st.CurrentTrick[len(st.CurrentTrick)-1].PlayerIndex
		return (last + 1) % st.Config.PlayerCount
	}

	leader := st.CurrentTrick[0].PlayerIndex
	played := make(map[int]bool, len(st.CurrentTrick))
	for _, p := range st.CurrentTrick {
		played[p.PlayerIndex] = true
	}
	if len(st.CurrentTrick) == 1 && leader != ghostSeat && !played[ghostSeat] {
		return ghostSeat
	}
	for seat := 0; seat < st.Config.PlayerCount; seat++ {
		if !played[seat] {
			return seat
		}
	}
	return -1
}

// autoPlayGhost plays Graybeard's top card while the trick is open and the
// rotation has reached the ghost. Tigress is played as Escape. It returns the
// card_played events for the ghost plays.
func autoPlayGhost(st *MatchState) []game.Event {
	if !st.Config.TwoPlayerGhost {
		return nil
	}
	var evs []game.Event
	for len(st.CurrentTrick) < ghostTableSize && len(st.GhostHand) > 0 && nextSeat(st) == ghostSeat {
		ghostCard := st.GhostHand[0]
		st.GhostHand = st.GhostHand[1:]
		ghostPlay := PlayedCard{
			Card:        ghostCard,
			PlayerIndex: ghostSeat,
			PlayOrder:   len(st.CurrentTrick),
			TigressMode: TigressModeEscape,
		}
		st.CurrentTrick = append(st.CurrentTrick, ghostPlay)
		evs = append(evs, game.Event{
			Type:    "card_played",
			Actor:   game.Actor{Seat: ghostSeat, Role: game.RoleBot, ID: "graybeard"},
			Payload: ghostPlay,
		})
	}
	return evs
}

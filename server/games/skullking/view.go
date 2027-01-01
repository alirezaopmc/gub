package skullking

import (
	"fmt"

	"github.com/manovaspace/gub/server/core/game"
)

type SkullKingView struct {
	Phase            string               `json:"phase"`
	RoundIndex       int                  `json:"roundIndex"`
	RoundsTotal      int                  `json:"roundsTotal"`
	HandSize         int                  `json:"handSize"`
	DealerIndex      int                  `json:"dealerIndex"`
	ExpectedTurnSeat int                  `json:"expectedTurnSeat"`
	PlayerNames      []string             `json:"playerNames"`
	MySeat           int                  `json:"mySeat"`
	MyHand           []Card               `json:"myHand,omitempty"`
	HandCounts       []int                `json:"handCounts"`
	TrickLeaderIndex int                  `json:"trickLeaderIndex"`
	CurrentTrick     []PlayedCard         `json:"currentTrick"`
	CompletedTricks  []TrickResult        `json:"completedTricks"`
	Bids             []*int               `json:"bids,omitempty"`
	BidsPlaced       []bool               `json:"bidsPlaced"`
	AmmoChoices      []AmmoChoice         `json:"ammoChoices,omitempty"`
	TricksWon        []int                `json:"tricksWon"`
	CumulativeScores []int                `json:"cumulativeScores"`
	RoundScores      []int                `json:"roundScores,omitempty"`
	PendingAbility   *PendingAbility      `json:"pendingAbility,omitempty"`
	PeekCards        []Card               `json:"peekCards,omitempty"`
	UndealtCount     int                  `json:"undealtCount"`
	RoundHistory     []RoundHistoryRecord `json:"roundHistory"`
	Winners          []int                `json:"winners,omitempty"`
}

func buildRoundPlayersData(st *MatchState) []PlayerRoundData {
	playersData := make([]PlayerRoundData, st.Config.PlayerCount)
	for i := 0; i < st.Config.PlayerCount; i++ {
		won := st.TricksWon[i]
		var harryDelta *int
		if i < len(st.HarryGiantBidDeltas) {
			harryDelta = st.HarryGiantBidDeltas[i]
		}
		playersData[i] = PlayerRoundData{
			Bid:                st.Bids[i],
			Won:                &won,
			Events:             st.RoundEvents[i],
			HarryGiantBidDelta: harryDelta,
			AmmoChoice:         st.AmmoChoices[i],
		}
	}
	return playersData
}

func enterScoringPhase(st *MatchState) game.Event {
	st.Phase = "scoring"
	st.RoundScores = make([]int, st.Config.PlayerCount)
	breakdowns := make([]RoundScoreBreakdown, st.Config.PlayerCount)
	playersData := buildRoundPlayersData(st)

	for i := 0; i < st.Config.PlayerCount; i++ {
		bd := ComputeRoundScoreBreakdown(ScoreBreakdownContext{
			HandSize:      st.HandSize,
			PlayerIndex:   i,
			Player:        playersData[i],
			RoundPlayers:  playersData,
			ScoringSystem: st.Config.ScoringSystem,
		})
		breakdowns[i] = bd
		st.RoundScores[i] = bd.Total
	}

	return game.Event{
		Type:  "round_scoring",
		Actor: game.Actor{Role: game.RoleSystem},
		Payload: map[string]any{
			"roundIndex":  st.RoundIndex,
			"breakdowns":  breakdowns,
			"roundScores": st.RoundScores,
		},
	}
}

func (s *SkullKingGame) View(state game.State, audience game.Audience) (any, error) {
	st := state.(*MatchState)
	pCount := st.Config.PlayerCount

	handCounts := make([]int, pCount)
	playerNames := make([]string, pCount)
	for i := 0; i < pCount; i++ {
		handCounts[i] = len(st.Hands[i])
		if i < len(st.Config.PlayerNames) && st.Config.PlayerNames[i] != "" {
			playerNames[i] = st.Config.PlayerNames[i]
		} else {
			playerNames[i] = fmt.Sprintf("Player %d", i+1)
		}
	}

	var myHand []Card
	if audience.Seat >= 0 && audience.Seat < pCount {
		myHand = st.Hands[audience.Seat]
	}

	// Mask bids and ammo choices during simultaneous bidding phase for other seats.
	// BidsPlaced exposes only whether each seat has locked in a bid.
	visibleBids := make([]*int, pCount)
	visibleAmmo := make([]AmmoChoice, pCount)
	bidsPlaced := make([]bool, pCount)
	for i := 0; i < pCount; i++ {
		bidsPlaced[i] = st.Bids[i] != nil
	}
	if st.Phase == "bidding" {
		for i := 0; i < pCount; i++ {
			if audience.Seat == i && st.Bids[i] != nil {
				visibleBids[i] = st.Bids[i]
				if i < len(st.AmmoChoices) {
					visibleAmmo[i] = st.AmmoChoices[i]
				}
			}
		}
	} else {
		visibleBids = st.Bids
		visibleAmmo = st.AmmoChoices
	}

	expectedTurn := -1
	if st.Phase == "playing" {
		expectedTurn = nextSeat(st)
	}

	var winners []int
	if st.Phase == "game_over" && len(st.CumulativeScores) > 0 {
		maxScore := st.CumulativeScores[0]
		for _, sc := range st.CumulativeScores[1:] {
			if sc > maxScore {
				maxScore = sc
			}
		}
		for i, sc := range st.CumulativeScores {
			if sc == maxScore {
				winners = append(winners, i)
			}
		}
	}

	var peekCards []Card
	if st.JuanitaPeekPlayer != nil && audience.Seat == *st.JuanitaPeekPlayer && st.Phase != "game_over" {
		peekCards = st.Undealt
	}

	return SkullKingView{
		Phase:            st.Phase,
		RoundIndex:       st.RoundIndex,
		RoundsTotal:      len(st.Config.RoundsSchema),
		HandSize:         st.HandSize,
		DealerIndex:      st.DealerIndex,
		ExpectedTurnSeat: expectedTurn,
		PlayerNames:      playerNames,
		MySeat:           audience.Seat,
		MyHand:           myHand,
		HandCounts:       handCounts,
		TrickLeaderIndex: st.TrickLeaderIndex,
		CurrentTrick:     st.CurrentTrick,
		CompletedTricks:  st.CompletedTricks,
		Bids:             visibleBids,
		BidsPlaced:       bidsPlaced,
		AmmoChoices:      visibleAmmo,
		TricksWon:        st.TricksWon,
		CumulativeScores: st.CumulativeScores,
		RoundScores:      st.RoundScores,
		PendingAbility:   st.PendingAbility,
		PeekCards:        peekCards,
		UndealtCount:     len(st.Undealt),
		RoundHistory:     st.RoundHistory,
		Winners:          winners,
	}, nil
}

func (s *SkullKingGame) Phase(state game.State) string {
	return state.(*MatchState).Phase
}

func (s *SkullKingGame) IsOver(state game.State) bool {
	return state.(*MatchState).Phase == "game_over"
}

import { describe, expect, it } from "vitest";
import {
  adaptGoViewToPublicMatchView,
  type GoSkullKingView,
  parseGoCardId,
} from "./go-view-adapter";

describe("adaptGoViewToPublicMatchView", () => {
  it("adapts a Go LobbyView using room summary and member", () => {
    const view = adaptGoViewToPublicMatchView(
      { phase: "lobby" },
      "ABCDE",
      {
        id: "room-1",
        code: "ABCDE",
        gameId: "skull-king",
        hostMemberId: "m1",
        maxPlayers: 4,
        started: false,
        players: [
          {
            id: "m1",
            name: "Alice",
            seat: 0,
            role: "host",
            isHost: true,
            connected: true,
          },
          {
            id: "m2",
            name: "Bob",
            seat: 1,
            role: "player",
            isHost: false,
            connected: true,
          },
        ],
      },
      { id: "m1", roomId: "room-1", name: "Alice", seat: 0, role: "host" },
      1,
    );

    expect(view.phase).toBe("lobby");
    expect(view.code).toBe("ABCDE");
    expect(view.viewerIsHost).toBe(true);
    expect(view.viewerSeat).toBe(0);
    expect(view.round).toBeNull();
    expect(view.players.map((p) => p.displayName)).toEqual(["Alice", "Bob"]);
  });

  it("adapts a Go SkullKingView in bidding phase without leaking hidden bids", () => {
    const raw: GoSkullKingView = {
      phase: "bidding",
      roundIndex: 0,
      roundsTotal: 10,
      handSize: 1,
      dealerIndex: 1,
      expectedTurnSeat: -1,
      mySeat: 0,
      myHand: [{ id: "black:14" }],
      handCounts: [1, 1],
      trickLeaderIndex: 0,
      currentTrick: [],
      completedTricks: [],
      bids: [1, null],
      bidsPlaced: [true, false],
      tricksWon: [0, 0],
      cumulativeScores: [0, 0],
      roundHistory: [],
    };

    const view = adaptGoViewToPublicMatchView(raw, "ABCDE", null, {
      id: "m1",
      roomId: "room-1",
      name: "Alice",
      seat: 0,
      role: "host",
    });

    expect(view.phase).toBe("in_progress");
    expect(view.round?.phase).toBe("bidding");
    expect(view.round?.bids).toEqual([{ bid: 1 }, { bid: null }]);
    expect(view.round?.bidsPlaced).toEqual([true, false]);
    expect(view.round?.hand).toHaveLength(1);
    expect(view.round?.hand[0]?.id).toBe("black:14");
    expect(view.round?.roundsTotal).toBe(10);
  });

  it("adapts scoring and game_over views cleanly", () => {
    const scoring: GoSkullKingView = {
      phase: "scoring",
      roundIndex: 0,
      roundsTotal: 1,
      handSize: 1,
      dealerIndex: 0,
      expectedTurnSeat: -1,
      mySeat: 0,
      handCounts: [0, 0],
      trickLeaderIndex: 0,
      currentTrick: [],
      completedTricks: [{ outcome: { type: "won", winnerIndex: 0 } }],
      bids: [1, 0],
      bidsPlaced: [true, true],
      tricksWon: [1, 0],
      cumulativeScores: [0, 0],
      roundScores: [20, 10],
      roundHistory: [],
    };

    const scoringView = adaptGoViewToPublicMatchView(
      scoring,
      "ZZZ",
      null,
      null,
    );
    expect(scoringView.provisionalScores).toEqual([20, 10]);
    expect(scoringView.round?.results?.[0]?.madeBid).toBe(true);

    const overView = adaptGoViewToPublicMatchView(
      {
        ...scoring,
        phase: "game_over",
        cumulativeScores: [20, 10],
        winners: [0],
      },
      "ZZZ",
      null,
      null,
    );
    expect(overView.phase).toBe("game_over");
    expect(overView.round).toBeNull();
    expect(overView.winners).toEqual([0]);
  });

  it("parses Go card IDs into Card objects", () => {
    expect(parseGoCardId("skull_king").def.kind).toBe("skull_king");
    expect(parseGoCardId("green:7").def).toEqual({
      kind: "suited",
      suit: "green",
      rank: 7,
    });
    expect(parseGoCardId("pirate:rosie").def).toEqual({
      kind: "pirate",
      pirate: "rosie",
    });
  });
});

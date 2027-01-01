import type {
  MatchConfig,
  MatchState,
} from "@/lib/games/skull-king/engine/types";

export type PublicPlayerRoundResult = {
  seatIndex: number;
  bid: number | null;
  won: number;
  main: number;
  bonus: number;
  total: number;
  madeBid: boolean;
};

export type PublicRoundSummary = {
  roundIndex: number;
  handSize: number;
  dealerIndex: number;
  leaderIndex: number;
  results: PublicPlayerRoundResult[];
};

export type PublicRoundView = {
  phase: NonNullable<MatchState["currentRound"]>["phase"];
  roundIndex: number;
  handSize: number;
  hand: NonNullable<MatchState["currentRound"]>["hands"][number];
  handCounts: number[];
  bids: Array<{ bid: number | null }>;
  /** Tracks which seats locked in a bid during bidding without exposing hidden values. */
  bidsPlaced?: boolean[];
  tricksWon: number[];
  dealerIndex: number;
  leaderIndex: number;
  trickLeaderIndex: number;
  expectedTurnSeat: number;
  roundsTotal: number;
  currentTrick: Array<{ seatIndex: number; cardId: string }>;
  pendingAbility: NonNullable<MatchState["currentRound"]>["pendingAbility"];
  roundScores: number[] | null;
  results: PublicPlayerRoundResult[] | null;
};

export type PublicMatchView = {
  code: string;
  phase: MatchState["phase"];
  version: number;
  config: MatchConfig;
  players: Array<{ seatIndex: number; displayName: string; isHost: boolean }>;
  cumulativeScores: number[];
  provisionalScores: number[];
  roundHistory: PublicRoundSummary[];
  winners: number[] | null;
  round: PublicRoundView | null;
  viewerIsHost: boolean;
  viewerSeat: number;
};

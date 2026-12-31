import type {
  MemberInfo,
  RoomSummary,
} from "@/lib/games/common/use-game-socket";
import { createCard } from "@/lib/games/skull-king/engine/cards";
import { defaultMatchConfig } from "@/lib/games/skull-king/engine/match-reducer";
import type { Card } from "@/lib/games/skull-king/engine/types";
import type {
  PublicMatchView,
  PublicPlayerRoundResult,
  PublicRoundSummary,
} from "@/lib/games/skull-king/session/match-store";

export type GoLobbyView = {
  phase: "lobby";
};

export type GoPlayedCard = {
  card: { id: string; def?: unknown };
  playerIndex: number;
  playOrder: number;
  tigressMode?: string;
};

export type GoSkullKingView = {
  phase: "bidding" | "playing" | "ability" | "scoring" | "game_over";
  roundIndex: number;
  roundsTotal?: number;
  handSize: number;
  dealerIndex?: number;
  expectedTurnSeat?: number;
  playerNames?: string[];
  mySeat: number;
  myHand?: Array<{ id: string }>;
  handCounts: number[];
  trickLeaderIndex: number;
  currentTrick: GoPlayedCard[];
  completedTricks: Array<{
    outcome: { type: string; winnerIndex?: number | null };
  }>;
  bids?: Array<number | null>;
  bidsPlaced?: boolean[];
  ammoChoices?: string[];
  tricksWon: number[];
  cumulativeScores: number[];
  roundScores?: number[];
  pendingAbility?: {
    pirate: "rosie" | "bendt" | "rascal" | "juanita" | "harry";
    winnerIndex: number;
    trickIndex: number;
    isFinalTrick: boolean;
  } | null;
  peekCards?: Array<{ id: string }>;
  undealtCount?: number;
  roundHistory: Array<{
    roundIndex: number;
    handSize: number;
    scores: Array<{ main: number; bonus: number; total: number }>;
  }>;
  winners?: number[];
};

export type GoRoomView = GoLobbyView | GoSkullKingView | PublicMatchView;

export function parseGoCardId(id: string): Card {
  if (id === "tigress") return createCard({ kind: "tigress" });
  if (id === "skull_king") return createCard({ kind: "skull_king" });
  if (id === "kraken") return createCard({ kind: "kraken" });
  if (id === "whale") return createCard({ kind: "whale" });
  if (id.startsWith("green:"))
    return createCard({
      kind: "suited",
      suit: "green",
      rank: Number(id.split(":")[1]),
    });
  if (id.startsWith("yellow:"))
    return createCard({
      kind: "suited",
      suit: "yellow",
      rank: Number(id.split(":")[1]),
    });
  if (id.startsWith("purple:"))
    return createCard({
      kind: "suited",
      suit: "purple",
      rank: Number(id.split(":")[1]),
    });
  if (id.startsWith("black:"))
    return createCard({
      kind: "suited",
      suit: "black",
      rank: Number(id.split(":")[1]),
    });
  if (id.startsWith("escape:"))
    return createCard({ kind: "escape", index: Number(id.split(":")[1]) });
  if (id.startsWith("pirate:"))
    return createCard({ kind: "pirate", pirate: id.split(":")[1] as "rosie" });
  if (id.startsWith("mermaid:"))
    return createCard({
      kind: "mermaid",
      mermaid: id.split(":")[1] as "alyra",
    });
  if (id.startsWith("loot:"))
    return createCard({ kind: "loot", index: Number(id.split(":")[1]) });
  return createCard({ kind: "escape", index: 0 });
}

export function isLegacyPublicMatchView(v: unknown): v is PublicMatchView {
  return (
    typeof v === "object" &&
    v !== null &&
    "players" in v &&
    Array.isArray((v as PublicMatchView).players)
  );
}

function resolvePlayers(
  room: RoomSummary | null,
  playerNames: string[] | undefined,
  count: number,
): PublicMatchView["players"] {
  if (room && room.players.length > 0) {
    return room.players.map((p) => ({
      seatIndex: p.seat,
      displayName: p.name,
      isHost: p.isHost,
    }));
  }
  return Array.from({ length: count }, (_, i) => ({
    seatIndex: i,
    displayName: playerNames?.[i] || `Player ${i + 1}`,
    isHost: i === 0,
  }));
}

function buildScoringResults(
  v: GoSkullKingView,
): PublicPlayerRoundResult[] | null {
  if (v.phase !== "scoring" || !v.roundScores) return null;
  const count = v.roundScores.length;
  return Array.from({ length: count }, (_, seatIndex) => {
    const bid = v.bids?.[seatIndex] ?? null;
    const won = v.tricksWon[seatIndex] ?? 0;
    const total = v.roundScores?.[seatIndex] ?? 0;
    return {
      seatIndex,
      bid,
      won,
      main: total,
      bonus: 0,
      total,
      madeBid: bid !== null && bid === won,
    };
  });
}

function buildHistory(v: GoSkullKingView): PublicRoundSummary[] {
  return (v.roundHistory ?? []).map((entry) => ({
    roundIndex: entry.roundIndex,
    handSize: entry.handSize,
    dealerIndex: v.dealerIndex ?? 0,
    leaderIndex: v.trickLeaderIndex ?? 0,
    results: entry.scores.map((s, seatIndex) => ({
      seatIndex,
      bid: null,
      won: 0,
      main: s.main,
      bonus: s.bonus,
      total: s.total,
      madeBid: s.main >= 0,
    })),
  }));
}

export function adaptGoViewToPublicMatchView(
  raw: GoRoomView,
  code: string,
  room: RoomSummary | null,
  member: MemberInfo | null,
  seq = 0,
): PublicMatchView {
  if (isLegacyPublicMatchView(raw)) {
    return raw;
  }

  const viewerSeat = member?.seat ?? ("mySeat" in raw ? raw.mySeat : -1);
  const viewerIsHost =
    member?.role === "host" ||
    (room != null && member != null && room.hostMemberId === member.id);

  if (raw.phase === "lobby") {
    const players = resolvePlayers(room, undefined, 0);
    const config = defaultMatchConfig(
      Math.max(2, room?.maxPlayers ?? players.length),
    );
    config.playerNames = players.map((p) => p.displayName);
    return {
      code: room?.code ?? code,
      phase: "lobby",
      version: seq,
      config,
      players,
      cumulativeScores: players.map(() => 0),
      provisionalScores: players.map(() => 0),
      roundHistory: [],
      winners: null,
      round: null,
      viewerIsHost,
      viewerSeat,
    };
  }

  const count = raw.cumulativeScores?.length ?? raw.handCounts?.length ?? 0;
  const players = resolvePlayers(room, raw.playerNames, count);
  const config = defaultMatchConfig(Math.max(2, count));
  config.playerNames = players.map((p) => p.displayName);
  const cumulative =
    raw.cumulativeScores ?? Array.from({ length: count }, () => 0);
  const provisional = cumulative.map((score, i) =>
    raw.phase === "scoring" && raw.roundScores
      ? score + (raw.roundScores[i] ?? 0)
      : score,
  );
  const roundsTotal = raw.roundsTotal ?? 10;
  const dealerIndex = raw.dealerIndex ?? 0;
  const expectedTurnSeat = raw.expectedTurnSeat ?? -1;

  const round =
    raw.phase === "game_over"
      ? null
      : {
          phase: raw.phase,
          roundIndex: raw.roundIndex,
          handSize: raw.handSize,
          hand: (raw.myHand ?? []).map((c) => parseGoCardId(c.id)),
          handCounts: raw.handCounts ?? [],
          bids: Array.from({ length: count }, (_, i) => ({
            bid: raw.bids?.[i] ?? null,
          })),
          bidsPlaced:
            raw.bidsPlaced ??
            Array.from({ length: count }, (_, i) => raw.bids?.[i] != null),
          tricksWon: raw.tricksWon ?? [],
          dealerIndex,
          leaderIndex: (dealerIndex + 1) % Math.max(1, count),
          trickLeaderIndex: raw.trickLeaderIndex,
          expectedTurnSeat,
          roundsTotal,
          currentTrick: (raw.currentTrick ?? []).map((p) => ({
            seatIndex: p.playerIndex,
            cardId: p.card.id,
          })),
          pendingAbility: raw.pendingAbility ?? null,
          roundScores: raw.roundScores ?? null,
          results: buildScoringResults(raw),
        };

  return {
    code: room?.code ?? code,
    phase: raw.phase === "game_over" ? "game_over" : "in_progress",
    version: seq,
    config,
    players,
    cumulativeScores: cumulative,
    provisionalScores: provisional,
    roundHistory: buildHistory(raw),
    winners: raw.winners ?? null,
    round,
    viewerIsHost,
    viewerSeat,
  };
}

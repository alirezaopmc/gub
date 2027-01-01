"use client";

import * as React from "react";
import { PlayingCard } from "@/components/games/skull-king/play/play-card";
import { PlayRoundHistory } from "@/components/games/skull-king/play/play-round-history";
import { PlayScoringPhase } from "@/components/games/skull-king/play/play-scoring-phase";
import { PlayVoyageStatsDialog } from "@/components/games/skull-king/play/play-voyage-stats-dialog";
import styles from "@/components/games/skull-king/play/styles/play.module.css";
import { RoundScoreBodyMotion } from "@/components/games/skull-king/round-score/round-body-motion";
import { Button } from "@/components/ui/button";
import { loadGameSession, startGameRoom } from "@/lib/games/common/game-client";
import { useGameSocket } from "@/lib/games/common/use-game-socket";
import { playCardSound } from "@/lib/games/skull-king/play/sounds";
import {
  adaptGoViewToPublicMatchView,
  type GoRoomView,
} from "@/lib/games/skull-king/session/go-view-adapter";
import type { PublicMatchView } from "@/lib/games/skull-king/session/view-types";

export function MatchTableClient({ code }: { code: string }) {
  const [token, setToken] = React.useState<string | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [actionError, setActionError] = React.useState<string | null>(null);

  React.useEffect(() => {
    const gameSession = loadGameSession(code);
    if (gameSession?.token) {
      setToken(gameSession.token);
      return;
    }
    setError("Session missing — rejoin from Play hub.");
  }, [code]);

  const socket = useGameSocket<GoRoomView>({
    token,
    roomCode: code,
  });

  const view = React.useMemo<PublicMatchView | null>(() => {
    if (!socket.view) return null;
    return adaptGoViewToPublicMatchView(
      socket.view,
      code,
      socket.room,
      socket.member,
      socket.lastSeq,
    );
  }, [socket.view, socket.room, socket.member, socket.lastSeq, code]);

  const dispatch = async (action: Record<string, unknown>) => {
    setActionError(null);

    if (token && action.type === "start_match") {
      try {
        await startGameRoom(token);
      } catch (e) {
        setActionError(
          e instanceof Error ? e.message : "Failed to start match.",
        );
      }
      return;
    }

    if (socket.status !== "connected") {
      setActionError(socket.error ?? "Not connected to match server.");
      return;
    }

    const cmdType =
      action.type === "advance_round"
        ? "confirm_round"
        : (action.type as string);
    if (!socket.dispatch(cmdType, action)) {
      setActionError(socket.error ?? "Not connected to match server.");
    }
  };

  if (error && !token) {
    return <p className="text-destructive">{error}</p>;
  }
  if (!view) {
    return (
      <p
        className={socket.error ? "text-destructive" : "text-muted-foreground"}
      >
        {socket.error ?? "Loading match…"}
      </p>
    );
  }

  return (
    <MatchTableInner
      view={view}
      dispatch={dispatch}
      actionError={actionError ?? socket.error}
    />
  );
}

function playerName(view: PublicMatchView, seat: number): string {
  return (
    view.players.find((p) => p.seatIndex === seat)?.displayName ??
    `Player ${seat + 1}`
  );
}

function MatchTableInner({
  view,
  dispatch,
  actionError,
}: {
  view: PublicMatchView;
  dispatch: (action: Record<string, unknown>) => Promise<void>;
  actionError: string | null;
}) {
  const [statsOpen, setStatsOpen] = React.useState(false);
  const gameOverOpenedRef = React.useRef(false);

  React.useEffect(() => {
    if (view.phase === "game_over" && !gameOverOpenedRef.current) {
      gameOverOpenedRef.current = true;
      setStatsOpen(true);
    }
  }, [view.phase]);

  const round = view.round;
  const myBid = round ? (round.bids[view.viewerSeat]?.bid ?? null) : null;
  const bidTarget =
    round?.bidsPlaced?.length ?? round?.bids.length ?? view.players.length;
  const bidsIn = round
    ? round.bidsPlaced
      ? round.bidsPlaced.filter(Boolean).length
      : round.bids.filter((b) => b.bid !== null).length
    : 0;
  const allBidsIn = round
    ? round.bidsPlaced
      ? round.bidsPlaced.every(Boolean)
      : round.bids.every((b) => b.bid !== null)
    : false;
  const showHand =
    round != null &&
    (round.phase === "bidding" ||
      round.phase === "playing" ||
      round.phase === "ability");
  const expectedTurnSeat = round?.expectedTurnSeat ?? -1;
  const canPlay =
    round?.phase === "playing" &&
    !round.pendingAbility &&
    expectedTurnSeat === view.viewerSeat;

  const headerScores =
    round?.phase === "scoring" ? view.provisionalScores : view.cumulativeScores;
  const scoringPhase = round?.phase === "scoring";

  const submitBid = (bid: number) => void dispatch({ type: "submit_bid", bid });

  const playCard = (cardId: string) => {
    playCardSound();
    void dispatch({ type: "play_card", cardId });
  };

  let phaseMessage: string | null = null;
  if (round?.phase === "bidding") {
    if (!allBidsIn) {
      phaseMessage =
        myBid !== null
          ? `Bid ${myBid} — waiting for ${bidTarget - bidsIn} more (${bidsIn}/${bidTarget} ready)`
          : `Choose your bid (${bidsIn}/${bidTarget} ready)`;
    }
  } else if (round?.phase === "playing") {
    phaseMessage = "All bids in — tricks begin!";
    if (canPlay) {
      phaseMessage = "Your turn — tap a card in your hand to play";
    } else if (expectedTurnSeat >= 0) {
      phaseMessage = `Waiting for ${playerName(view, expectedTurnSeat)}…`;
    }
  } else if (round?.phase === "ability") {
    phaseMessage = "Pirate ability — resolve before play continues";
  } else if (round?.phase === "scoring") {
    phaseMessage = view.viewerIsHost
      ? `Round ${round.roundIndex + 1} complete — review scores, then continue`
      : `Round ${round.roundIndex + 1} complete — review results`;
  }

  const activeSeat =
    round?.phase === "playing" && expectedTurnSeat >= 0 ? expectedTurnSeat : -1;

  const roundMotionKey = round?.roundIndex ?? view.roundHistory.length;

  return (
    <div className="flex flex-col gap-6">
      <header className="flex items-center justify-between gap-4">
        <div>
          <h2 className="font-headline text-2xl font-semibold text-primary">
            Match {view.code}
          </h2>
          <p className="text-sm text-muted-foreground capitalize">
            {view.phase.replace("_", " ")}
          </p>
        </div>
        <div className="text-right text-sm tabular-nums">
          {view.players.map((p) => {
            const roundScore = round?.roundScores?.[p.seatIndex];
            return (
              <div
                key={p.seatIndex}
                className={
                  activeSeat === p.seatIndex
                    ? styles.activePlayer
                    : scoringPhase
                      ? styles.provisionalScore
                      : undefined
                }
              >
                {p.displayName}: {headerScores[p.seatIndex] ?? 0}
                {activeSeat === p.seatIndex ? " · turn" : ""}
                {scoringPhase && roundScore != null ? (
                  <span className={styles.scoreDelta}>
                    {" "}
                    ({roundScore >= 0 ? "+" : ""}
                    {roundScore})
                  </span>
                ) : null}
              </div>
            );
          })}
        </div>
      </header>

      {view.phase === "lobby" ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm">
            Players ({view.players.length}) — starts when at least 2 joined
          </p>
          <ul className="text-sm">
            {view.players.map((p) => (
              <li key={p.seatIndex}>
                {p.displayName} {p.isHost ? "(host)" : ""}
              </li>
            ))}
          </ul>
          {view.viewerIsHost ? (
            <Button
              variant="branded"
              disabled={view.players.length < 2}
              onClick={() => void dispatch({ type: "start_match" })}
            >
              Start voyage
            </Button>
          ) : null}
        </div>
      ) : null}

      <RoundScoreBodyMotion roundIndex={roundMotionKey}>
        {round && round.phase !== "scoring" ? (
          <div className="text-sm text-muted-foreground">
            <p>
              Round {round.roundIndex + 1} of {round.roundsTotal} ·{" "}
              {round.handSize} card
              {round.handSize === 1 ? "" : "s"} each
            </p>
            <p>
              Dealer: {playerName(view, round.dealerIndex)} · Leads:{" "}
              {playerName(view, round.leaderIndex)}
            </p>
          </div>
        ) : null}

        {actionError ? (
          <p className="rounded-lg border border-destructive/50 bg-destructive/10 px-4 py-2 text-sm text-destructive">
            {actionError}
          </p>
        ) : null}

        {phaseMessage ? (
          <p
            className={`rounded-lg border px-4 py-3 text-sm ${canPlay ? styles.statusYourTurn : styles.statusBanner}`}
            role="status"
          >
            {phaseMessage}
          </p>
        ) : null}

        {round?.phase === "bidding" && !allBidsIn ? (
          <div className="flex flex-col gap-3">
            <p className="font-label text-xs tracking-wide text-muted-foreground uppercase">
              Your bid
            </p>
            <div className="flex flex-wrap gap-2">
              {Array.from({ length: round.handSize + 1 }, (_, bid) => (
                <Button
                  key={`bid-option-${bid}`}
                  size="sm"
                  variant={myBid === bid ? "branded" : "outline"}
                  onClick={() => submitBid(bid)}
                >
                  {bid}
                </Button>
              ))}
            </div>
            {myBid !== null ? (
              <p className="text-xs text-muted-foreground">
                Tap another number to change your bid before everyone is ready.
              </p>
            ) : null}
          </div>
        ) : null}

        {round?.phase === "playing" ? (
          <div className="flex flex-col gap-2">
            <p className="font-label text-xs tracking-wide text-muted-foreground uppercase">
              Current trick
            </p>
            <div
              className={`${styles.trickArea} flex min-h-[6rem] flex-wrap items-center justify-center gap-2`}
            >
              {round.currentTrick.length > 0 ? (
                round.currentTrick.map((p) => (
                  <div
                    key={`${p.seatIndex}-${p.cardId}`}
                    className="flex flex-col items-center gap-1"
                  >
                    <PlayingCard cardId={p.cardId} small />
                    <span className="text-[0.65rem] text-muted-foreground">
                      {playerName(view, p.seatIndex)}
                    </span>
                  </div>
                ))
              ) : (
                <p className="text-sm text-muted-foreground">
                  No cards played yet
                </p>
              )}
            </div>
          </div>
        ) : null}

        {showHand ? (
          <div className="flex flex-col gap-2">
            <p className="font-label text-xs tracking-wide text-muted-foreground uppercase">
              Your hand
            </p>
            <div
              className={`${styles.handRow} flex flex-wrap justify-center gap-2`}
            >
              {round.hand.length > 0 ? (
                round.hand.map((c) => (
                  <PlayingCard
                    key={c.id}
                    cardId={c.id}
                    playable={canPlay}
                    onClick={canPlay ? () => playCard(c.id) : undefined}
                  />
                ))
              ) : (
                <p className="text-sm text-muted-foreground">
                  No cards in hand.
                </p>
              )}
            </div>
          </div>
        ) : null}

        {round?.phase === "scoring" ? (
          <PlayScoringPhase
            view={view}
            dispatch={dispatch}
            onOpenStandings={() => setStatsOpen(true)}
          />
        ) : null}
      </RoundScoreBodyMotion>

      {view.phase !== "lobby" ? (
        <div className="flex items-center justify-between gap-2">
          <PlayRoundHistory view={view} />
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setStatsOpen(true)}
          >
            Standings
          </Button>
        </div>
      ) : null}

      {view.phase === "game_over" && view.winners ? (
        <p className="font-headline text-lg text-primary">
          {view.winners.length > 1 ? "Shared victory!" : "Winner!"}{" "}
          {view.winners.map((i) => view.players[i]?.displayName).join(", ")}
        </p>
      ) : null}

      <PlayVoyageStatsDialog
        view={view}
        open={statsOpen}
        onOpenChange={setStatsOpen}
      />
    </div>
  );
}

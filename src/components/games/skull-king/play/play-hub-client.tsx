"use client";

import { useRouter } from "next/navigation";
import * as React from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { createGameRoom, joinGameRoom } from "@/lib/games/common/game-client";

export function PlayHubClient() {
  const router = useRouter();
  const [hostName, setHostName] = React.useState("");
  const [playerCount, setPlayerCount] = React.useState(3);
  const [scoringSystem, setScoringSystem] = React.useState<
    "classic" | "rascal"
  >("classic");
  const [joinCode, setJoinCode] = React.useState("");
  const [joinName, setJoinName] = React.useState("");
  const [joinRole, setJoinRole] = React.useState<"player" | "viewer">("player");
  const [error, setError] = React.useState<string | null>(null);
  const [loading, setLoading] = React.useState(false);

  const createMatch = async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await createGameRoom(
        "skull-king",
        hostName || "Host",
        playerCount,
        {
          scoringSystem,
          twoPlayerGhost: playerCount === 2,
        },
      );
      router.push(`/games/skull-king/play/m/${data.room.code}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to create match");
    } finally {
      setLoading(false);
    }
  };

  const joinMatch = async () => {
    setLoading(true);
    setError(null);
    const code = joinCode.trim().toUpperCase();

    if (joinRole === "viewer") {
      router.push(`/games/skull-king/viewer/${code}`);
      setLoading(false);
      return;
    }

    try {
      const data = await joinGameRoom(code, joinName || "Sailor", "player");
      router.push(`/games/skull-king/play/m/${data.room.code}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to join match");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="flex flex-col gap-8">
      <header>
        <h2 className="font-headline text-3xl font-semibold text-primary">
          Play live
        </h2>
        <p className="mt-2 text-muted-foreground">
          Create a match, join a table, or launch the Table Display viewer.
        </p>
      </header>

      {error ? <p className="text-destructive text-sm">{error}</p> : null}

      <Card>
        <CardHeader>
          <CardTitle className="text-base" id="host-heading">
            Host new match
          </CardTitle>
        </CardHeader>
        <CardContent>
          <form
            aria-labelledby="host-heading"
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              if (!loading) void createMatch();
            }}
          >
            <label className="flex flex-col gap-1 text-sm" htmlFor="host-name">
              Your name
              <input
                id="host-name"
                name="displayName"
                type="text"
                required
                maxLength={24}
                autoComplete="nickname"
                enterKeyHint="next"
                className="rounded-md border border-border bg-background px-3 py-2 text-base"
                value={hostName}
                onChange={(e) => setHostName(e.target.value)}
              />
            </label>

            <div className="grid grid-cols-2 gap-3">
              <label
                className="flex flex-col gap-1 text-sm"
                htmlFor="player-count"
              >
                Players
                <select
                  id="player-count"
                  className="rounded-md border border-border bg-background px-3 py-2 text-base"
                  value={playerCount}
                  onChange={(e) => setPlayerCount(Number(e.target.value))}
                >
                  <option value={2}>2 players (Graybeard Ghost)</option>
                  <option value={3}>3 players</option>
                  <option value={4}>4 players</option>
                  <option value={5}>5 players</option>
                  <option value={6}>6 players</option>
                  <option value={7}>7 players</option>
                  <option value={8}>8 players</option>
                </select>
              </label>

              <label
                className="flex flex-col gap-1 text-sm"
                htmlFor="scoring-system"
              >
                Scoring system
                <select
                  id="scoring-system"
                  className="rounded-md border border-border bg-background px-3 py-2 text-base"
                  value={scoringSystem}
                  onChange={(e) =>
                    setScoringSystem(e.target.value as "classic" | "rascal")
                  }
                >
                  <option value="classic">Classic Scoring</option>
                  <option value="rascal">Rascal&apos;s Scoring</option>
                </select>
              </label>
            </div>

            <Button variant="branded" disabled={loading} type="submit">
              Create match
            </Button>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base" id="join-heading">
            Join or spectate match
          </CardTitle>
        </CardHeader>
        <CardContent>
          <form
            aria-labelledby="join-heading"
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              if (!loading && joinCode.length >= 2) void joinMatch();
            }}
          >
            <div className="flex gap-2">
              <Button
                type="button"
                size="sm"
                variant={joinRole === "player" ? "branded" : "outline"}
                onClick={() => setJoinRole("player")}
                className="flex-1"
              >
                Join as Player
              </Button>
              <Button
                type="button"
                size="sm"
                variant={joinRole === "viewer" ? "branded" : "outline"}
                onClick={() => setJoinRole("viewer")}
                className="flex-1"
              >
                Table Display Viewer
              </Button>
            </div>

            <label className="flex flex-col gap-1 text-sm" htmlFor="join-code">
              Match code
              <input
                id="join-code"
                name="code"
                type="text"
                required
                minLength={2}
                maxLength={6}
                pattern="[A-Za-z0-9]{2,6}"
                autoComplete="off"
                autoCapitalize="characters"
                autoCorrect="off"
                spellCheck={false}
                enterKeyHint={joinRole === "player" ? "next" : "go"}
                placeholder="e.g. ABCDE"
                className="rounded-md border border-border bg-background px-3 py-2 text-base uppercase font-mono tracking-wider"
                value={joinCode}
                onChange={(e) =>
                  setJoinCode(e.target.value.replace(/[^a-zA-Z0-9]/g, ""))
                }
              />
            </label>

            {joinRole === "player" && (
              <label
                className="flex flex-col gap-1 text-sm"
                htmlFor="join-name"
              >
                Your name
                <input
                  id="join-name"
                  name="displayName"
                  type="text"
                  required
                  maxLength={24}
                  autoComplete="nickname"
                  enterKeyHint="go"
                  className="rounded-md border border-border bg-background px-3 py-2 text-base"
                  value={joinName}
                  onChange={(e) => setJoinName(e.target.value)}
                />
              </label>
            )}

            <Button
              variant="outline"
              disabled={loading || joinCode.length < 2}
              type="submit"
            >
              {joinRole === "player" ? "Join match" : "Open Table Display"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}

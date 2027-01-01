---
title: Adding a game
description: How to add a second title to GUB — routes, components, lib, and docs.
audience: contributor
section: contributing
order: 1
---

# Adding a game

Skull King is the reference implementation. Follow the same slices when adding game `<slug>`.

## 1. Register on the hub

Add a tile in `src/app/page.tsx` (`games` array) with title, href, and cover image under `public/games/<slug>/`. The available title count updates automatically from `games.length`.

## 2. Routes

```
src/app/games/<slug>/
├── page.tsx              # Hub
├── docs/page.tsx         # Rules (markdown-driven)
├── play/                 # Optional live play
├── viewer/[code]/        # Optional TV/tablet public view
└── calculator/           # Optional scoring tool
```

Use `src/app/games/layout.tsx` for shared game chrome.

## 3. Components

```
src/components/games/<slug>/
├── hub/
├── setup/
├── play/
├── viewer/
├── docs/
└── shared/               # Section chrome reused in-flow
```

One subfolder per major route. CSS modules under each flow's `styles/`. See [source-organization.md](../source-organization.md).

## 4. Go Game Server Plugin (Authoritative Multiplayer)

All live multiplayer runs on the authoritative Go server (`server/`). Do **not** add in-memory Next.js API routes for match state.

```
server/games/<slug>/
├── game.go               # Implements game.Game (+ event.StateUnmarshaler)
├── view.go               # View projection and hidden-info masking
├── snapshot_replay_test.go
└── game_test.go          # Deterministic lifecycle and race tests
```

1. Implement `game.Game` (`Def()`, `Setup()`, `Validate()`, `Apply()`, `Tick()`, `View()`, `Phase()`, `IsOver()`).
2. Implement `event.StateUnmarshaler` (`UnmarshalState([]byte) (game.State, error)`) so rooms restore from Postgres snapshots instead of replaying the full command log from seq 1.
3. If the game uses randomness, store a serializable PRNG in game state (see `Mulberry32` in `server/games/skullking/` or `SplitMix` in `server/games/arena/`) — never `math/rand`.
4. Self-register in `init()`:
   ```go
   func init() {
       _ = registry.Register(&YourGame{})
   }
   ```
5. Blank-import in `server/cmd/server/main.go`:
   ```go
   _ "github.com/manovaspace/gub/server/games/<slug>"
   ```
6. Guard secret state in tests with `view.AssertNoHiddenInfoLeak`.
7. Verify with `go vet ./... && go test -race ./games/<slug>/...`.

## 5. Pure TypeScript Logic (Optional — Offline / Calculator)

```
src/lib/games/<slug>/
├── round-score/          # Offline scoring helpers, if applicable
├── session/              # View types and Go view adapter
└── types.ts
```

**No React imports** in `lib/` — keeps logic testable from Vitest. Do not duplicate the Go game engine in TypeScript unless the game needs offline play or a golden-vector oracle.

## 6. Client Real-Time Connection

Connect your client UI to the Go server using the common HTTP client and WebSocket hook:

```typescript
import {
  createGameRoom,
  joinGameRoom,
  startGameRoom,
} from "@/lib/games/common/game-client";
import { useGameSocket } from "@/lib/games/common/use-game-socket";

const { status, view, room, member, dispatch } = useGameSocket<YourGameView>({
  token: sessionToken,
  roomCode: code,
});
```

Create a Table Display viewer at `/games/<slug>/viewer/[code]` for TV/tablet public views using `navigator.wakeLock`.

## 7. Documentation

```
docs/games/<slug>/
├── index.md
├── rules/
├── app/
└── reference/
```

Copy scaffolds from [docs/shared/templates/](../shared/templates/). Register pages in the game `index.md`.

Shared docs shell lives in `src/components/docs/`. Keep game-specific MDX widgets (like Skull King's `CardRef` / `SuitSwatch`) scoped to the game instead of adding new game imports to shared docs code.

## 8. Design

Use semantic tokens from [design-system.md](../design-system.md). Game-specific accents can extend `theme-base.css` (see Skull King suit colors).

## Checklist

- [ ] Hub tile + cover asset
- [ ] `server/games/<slug>/` with `game.Game`, `event.StateUnmarshaler`, and race/snapshot tests
- [ ] Blank import in `server/cmd/server/main.go`
- [ ] `components/games/<slug>/` slices + `lib/games/<slug>/session/` view types
- [ ] `docs/games/<slug>/` markdown
- [ ] `go vet ./... && go test -race ./...` + `bun run test:run && bun run lint && bun run typecheck` pass

## Related

- [Skull King index](../games/skull-king/index.md)
- [Local development](./local-dev.md)

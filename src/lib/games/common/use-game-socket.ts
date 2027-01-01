import * as React from "react";

export type ConnectionStatus =
  | "connecting"
  | "connected"
  | "disconnected"
  | "reconnecting";

export type MemberInfo = {
  id: string;
  roomId: string;
  name: string;
  seat: number;
  role: "host" | "player" | "viewer" | "bot";
};

export type RoomPlayer = {
  id: string;
  name: string;
  seat: number;
  role: "host" | "player" | "viewer" | "bot";
  isHost: boolean;
  connected: boolean;
};

export type RoomSummary = {
  id: string;
  code: string;
  gameId: string;
  hostMemberId: string;
  maxPlayers: number;
  started: boolean;
  players: RoomPlayer[];
};

export type ServerMessage<T = unknown> = {
  type: "welcome" | "event" | "view" | "error" | "pong";
  error?: string;
  errorCode?: string;
  seq?: number;
  member?: MemberInfo;
  room?: RoomSummary;
  event?: unknown;
  view?: T;
  timestamp: string;
};

export type UseGameSocketOptions<T> = {
  token: string | null;
  roomCode?: string;
  url?: string;
  onEvent?: (event: unknown) => void;
  onError?: (err: string) => void;
  initialView?: T;
};

const FATAL_ERROR_CODES = new Set([
  "AUTH_FAILED",
  "INVALID_MESSAGE",
  "MISSING_TOKEN",
  "BAD_HANDSHAKE",
]);

const RECONNECT_BASE_MS = 500;
const RECONNECT_MAX_MS = 15000;

export function getWsBaseUrl(): string {
  if (typeof window === "undefined") return "ws://localhost:8080/ws";
  if (process.env.NEXT_PUBLIC_GAME_WS_URL) {
    return process.env.NEXT_PUBLIC_GAME_WS_URL;
  }
  const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
  if (process.env.NODE_ENV === "production") {
    return `${protocol}//${window.location.host}/ws`;
  }
  // If running Next dev on port 10052, default backend is port 8080
  const host = window.location.hostname;
  return `${protocol}//${host}:8080/ws`;
}

export function useGameSocket<T = unknown>({
  token,
  url,
  onEvent,
  onError,
  initialView,
}: UseGameSocketOptions<T>) {
  const [status, setStatus] = React.useState<ConnectionStatus>("disconnected");
  const [view, setView] = React.useState<T | null>(initialView ?? null);
  const [member, setMember] = React.useState<MemberInfo | null>(null);
  const [room, setRoom] = React.useState<RoomSummary | null>(null);
  const [lastSeq, setLastSeq] = React.useState<number>(0);
  const [error, setError] = React.useState<string | null>(null);

  const wsRef = React.useRef<WebSocket | null>(null);
  const reconnectTimeoutRef = React.useRef<number | null>(null);
  const pingIntervalRef = React.useRef<number | null>(null);
  const shouldReconnect = React.useRef<boolean>(true);
  const reconnectAttemptRef = React.useRef<number>(0);
  const onEventRef = React.useRef(onEvent);
  const onErrorRef = React.useRef(onError);

  React.useEffect(() => {
    onEventRef.current = onEvent;
  }, [onEvent]);

  React.useEffect(() => {
    onErrorRef.current = onError;
  }, [onError]);

  const resolvedUrl = React.useMemo(() => url || getWsBaseUrl(), [url]);

  const connect = React.useCallback(() => {
    if (!token) {
      setStatus("disconnected");
      return;
    }

    if (wsRef.current) {
      wsRef.current.close();
    }

    setStatus("connecting");
    setError(null);

    const ws = new WebSocket(resolvedUrl);
    wsRef.current = ws;

    ws.onopen = () => {
      reconnectAttemptRef.current = 0;
      setStatus("connected");
      setError(null);

      // Authenticate via first frame so tokens stay out of URL query strings/logs.
      ws.send(JSON.stringify({ type: "join", token }));

      // Setup ping heartbeat
      pingIntervalRef.current = window.setInterval(() => {
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: "ping" }));
        }
      }, 15000);
    };

    ws.onmessage = (event) => {
      try {
        const msg: ServerMessage<T> = JSON.parse(event.data);
        if (typeof msg.seq === "number" && msg.seq > 0) {
          setLastSeq(msg.seq);
        }

        switch (msg.type) {
          case "welcome":
            if (msg.member) setMember(msg.member);
            if (msg.room) setRoom(msg.room);
            if (msg.view) setView(msg.view);
            break;

          case "view":
            if (msg.room) setRoom(msg.room);
            if (msg.view) setView(msg.view);
            break;

          case "event":
            if (msg.event && onEventRef.current) onEventRef.current(msg.event);
            break;

          case "error": {
            const message = msg.error || "Unknown server error";
            setError(message);
            if (msg.errorCode && FATAL_ERROR_CODES.has(msg.errorCode)) {
              shouldReconnect.current = false;
            }
            if (onErrorRef.current) onErrorRef.current(message);
            break;
          }

          case "pong":
            break;
        }
      } catch {
        // Ignored unparsable
      }
    };

    ws.onclose = () => {
      setStatus("disconnected");
      if (pingIntervalRef.current) {
        clearInterval(pingIntervalRef.current);
        pingIntervalRef.current = null;
      }

      if (shouldReconnect.current) {
        const attempt = reconnectAttemptRef.current++;
        const expDelay = Math.min(
          RECONNECT_MAX_MS,
          RECONNECT_BASE_MS * 2 ** attempt,
        );
        const jitter = Math.random() * expDelay * 0.25;
        setStatus("reconnecting");
        reconnectTimeoutRef.current = window.setTimeout(() => {
          connect();
        }, expDelay + jitter);
      }
    };

    ws.onerror = () => {
      setError("WebSocket connection failed");
    };
  }, [resolvedUrl, token]);

  React.useEffect(() => {
    shouldReconnect.current = true;
    reconnectAttemptRef.current = 0;
    connect();

    return () => {
      shouldReconnect.current = false;
      if (reconnectTimeoutRef.current) {
        clearTimeout(reconnectTimeoutRef.current);
      }
      if (pingIntervalRef.current) {
        clearInterval(pingIntervalRef.current);
      }
      if (wsRef.current) {
        wsRef.current.close();
      }
    };
  }, [connect]);

  const dispatch = React.useCallback((cmdType: string, payload?: unknown) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) {
      return false;
    }
    wsRef.current.send(
      JSON.stringify({
        type: "command",
        cmdType,
        payload,
      }),
    );
    return true;
  }, []);

  const resync = React.useCallback(() => {
    if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
      wsRef.current.send(
        JSON.stringify({
          type: "resync",
          lastSeq,
        }),
      );
    }
  }, [lastSeq]);

  return {
    status,
    view,
    member,
    room,
    lastSeq,
    error,
    dispatch,
    resync,
    reconnect: connect,
  };
}

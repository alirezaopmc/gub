-- 003_node_registry.sql
-- Tracks live gub-server nodes so non-owner nodes can transparently proxy HTTP/WS traffic.

CREATE TABLE IF NOT EXISTS node_registry (
    node_id VARCHAR(128) PRIMARY KEY,
    internal_url TEXT NOT NULL,
    last_seen TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

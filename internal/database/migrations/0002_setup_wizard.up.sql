CREATE TABLE setup_sessions (
    session_id TEXT PRIMARY KEY,
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    administrator_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'deploying', 'deployed', 'cancelled', 'failed')),
    configuration JSONB NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX setup_one_active_session_per_guild ON setup_sessions(guild_id) WHERE status IN ('draft', 'deploying');
CREATE TABLE setup_configurations (
    guild_id TEXT PRIMARY KEY REFERENCES guilds(discord_id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES setup_sessions(session_id),
    configuration JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE setup_operations (
    session_id TEXT NOT NULL REFERENCES setup_sessions(session_id) ON DELETE CASCADE,
    operation_key TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('completed', 'failed')),
    error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, operation_key)
);
CREATE TABLE setup_deployments (
    session_id TEXT PRIMARY KEY REFERENCES setup_sessions(session_id) ON DELETE CASCADE,
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'partial', 'failed')),
    result JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);
CREATE TABLE guild_channels (
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    channel_name TEXT NOT NULL,
    channel_type SMALLINT NOT NULL,
    category_key TEXT NOT NULL DEFAULT '',
    managed_by_setup BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guild_id, channel_id),
    UNIQUE (guild_id, category_key, channel_name)
);
CREATE TABLE guild_roles (
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    role_id TEXT NOT NULL,
    role_name TEXT NOT NULL,
    managed_by_setup BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guild_id, role_id),
    UNIQUE (guild_id, role_name)
);
CREATE INDEX setup_sessions_guild_updated_idx ON setup_sessions(guild_id, updated_at DESC);

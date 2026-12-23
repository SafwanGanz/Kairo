CREATE TABLE guilds (
    discord_id TEXT PRIMARY KEY,
    name TEXT NOT NULL DEFAULT '',
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT guilds_discord_id_nonempty CHECK (discord_id <> '')
);

CREATE TABLE guild_settings (
    guild_id TEXT PRIMARY KEY REFERENCES guilds(discord_id) ON DELETE CASCADE,
    locale TEXT NOT NULL DEFAULT 'en',
    timezone TEXT NOT NULL DEFAULT 'UTC',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE guild_modules (
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    module_key TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guild_id, module_key),
    CONSTRAINT guild_modules_key_nonempty CHECK (module_key <> '')
);

CREATE INDEX guild_modules_enabled_idx ON guild_modules (module_key, guild_id) WHERE enabled;

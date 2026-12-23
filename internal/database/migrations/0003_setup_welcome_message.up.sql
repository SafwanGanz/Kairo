CREATE TABLE guild_welcome_messages (
    guild_id TEXT PRIMARY KEY REFERENCES guilds(discord_id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT guild_welcome_messages_channel_id_nonempty CHECK (channel_id <> ''),
    CONSTRAINT guild_welcome_messages_message_id_nonempty CHECK (message_id <> '')
);

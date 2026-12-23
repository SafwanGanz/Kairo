CREATE TABLE self_assignable_roles (
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    role_id TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guild_id, role_id)
);

CREATE TABLE community_polls (
    poll_id TEXT PRIMARY KEY,
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    creator_id TEXT NOT NULL,
    question TEXT NOT NULL,
    options JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at TIMESTAMPTZ
);
CREATE INDEX community_polls_guild_status_idx ON community_polls(guild_id, status, created_at DESC);

CREATE TABLE community_poll_votes (
    poll_id TEXT NOT NULL REFERENCES community_polls(poll_id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    option_index SMALLINT NOT NULL CHECK (option_index >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (poll_id, user_id)
);

CREATE TABLE community_suggestions (
    suggestion_id TEXT PRIMARY KEY,
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    author_id TEXT NOT NULL,
    suggestion TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'declined')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX community_suggestions_guild_status_idx ON community_suggestions(guild_id, status, created_at DESC);

CREATE TABLE community_suggestion_votes (
    suggestion_id TEXT NOT NULL REFERENCES community_suggestions(suggestion_id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    vote SMALLINT NOT NULL CHECK (vote IN (-1, 1)),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (suggestion_id, user_id)
);

CREATE TABLE moderation_cases (
    case_id BIGSERIAL PRIMARY KEY,
    guild_id TEXT NOT NULL REFERENCES guilds(discord_id) ON DELETE CASCADE,
    moderator_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('warn', 'timeout', 'kick', 'ban', 'automod')),
    reason TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX moderation_cases_guild_target_idx ON moderation_cases(guild_id, target_id, created_at DESC);

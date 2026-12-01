-- captcha_kept_restrictions holds a restriction that was already on a member
-- when their captcha challenge began, such as an admin's mute that outlived
-- a leave and a rejoin. The challenge mutes over it; when the captcha lets the
-- member in, it restores this restriction instead of the chat's defaults, so
-- the captcha never lifts a restriction it did not impose.
--
-- One row per member, deleted with the member's captcha hold. permissions is
-- the JSON of the Bot API ChatPermissions; until_date is the restriction's
-- Unix end, 0 for none.
--
-- Applied once inside a transaction by the Go runner and scripts/migrate_psql.sh;
-- the statements are idempotent.

CREATE TABLE IF NOT EXISTS captcha_kept_restrictions (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    chat_id BIGINT NOT NULL REFERENCES chats (chat_id) ON DELETE CASCADE,
    permissions TEXT NOT NULL,
    until_date BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_captcha_kept_restriction_user_chat
    ON captcha_kept_restrictions (user_id, chat_id);
-- The unique index serves the user_id foreign key; chat_id needs its own.
CREATE INDEX IF NOT EXISTS idx_captcha_kept_restrictions_chat_id
    ON captcha_kept_restrictions (chat_id);

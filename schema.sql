CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    github_id INTEGER UNIQUE NOT NULL,
    username TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    avatar_url TEXT NOT NULL DEFAULT '',
    bio TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sessions (
    token TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    author_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    content TEXT NOT NULL,
    content_html TEXT NOT NULL,
    parent_post_id INTEGER REFERENCES posts(id) ON DELETE CASCADE,
    parent_post_revision_id INTEGER REFERENCES post_revisions(id) ON DELETE SET NULL,
    quote_of_id INTEGER REFERENCES posts(id) ON DELETE SET NULL,
    quote_of_revision_id INTEGER REFERENCES post_revisions(id) ON DELETE SET NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    edited_at DATETIME,
    like_count INTEGER NOT NULL DEFAULT 0,
    repost_count INTEGER NOT NULL DEFAULT 0,
    comment_count INTEGER NOT NULL DEFAULT 0,
    current_revision_id INTEGER REFERENCES post_revisions(id) ON DELETE SET NULL,
    revision_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS post_revisions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    revision_number INTEGER NOT NULL,
    content TEXT NOT NULL,
    content_html TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (post_id, revision_number)
);

CREATE TABLE IF NOT EXISTS follows (
    follower_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    following_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (follower_id, following_id)
);

CREATE TABLE IF NOT EXISTS likes (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS reposts (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    post_revision_id INTEGER REFERENCES post_revisions(id) ON DELETE SET NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS bookmarks (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS uploads (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    filename TEXT NOT NULL,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Indexes
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS idx_posts_author ON posts(author_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_posts_created ON posts(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_posts_parent ON posts(parent_post_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_posts_current_revision ON posts(current_revision_id);
CREATE INDEX IF NOT EXISTS idx_post_revisions_post ON post_revisions(post_id, revision_number DESC);
CREATE INDEX IF NOT EXISTS idx_follows_follower ON follows(follower_id);
CREATE INDEX IF NOT EXISTS idx_follows_following ON follows(following_id);
CREATE INDEX IF NOT EXISTS idx_reposts_post_revision ON reposts(post_revision_id);

-- Post classification and feed personalization

CREATE TABLE IF NOT EXISTS post_classifications (
    post_id INTEGER PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
    quality TEXT NOT NULL CHECK (quality IN ('substantive', 'average', 'low')),
    positive_signal TEXT CHECK (positive_signal IN ('technical-depth', 'lesson-learned', 'paper-share', 'code-release', 'open-question')),
    confidence REAL NOT NULL DEFAULT 1.0,
    classified_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    classified_revision_id INTEGER REFERENCES post_revisions(id) ON DELETE SET NULL,
    classifier_version TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS post_topics (
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    topic TEXT NOT NULL CHECK (topic IN ('llm', 'training', 'inference', 'agents', 'evals', 'hardware', 'safety', 'multimodal', 'code', 'science', 'data', 'interp', 'infra', 'research', 'career', 'tools', 'opinion', 'show', 'other')),
    PRIMARY KEY (post_id, topic)
);

CREATE TABLE IF NOT EXISTS post_flags (
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    flag TEXT NOT NULL CHECK (flag IN ('promo-hard', 'promo-soft', 'hype-cycle', 'engagement-bait', 'karma-farm', 'ai-slop')),
    PRIMARY KEY (post_id, flag)
);

CREATE TABLE IF NOT EXISTS user_feed_settings (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    feed_mode TEXT NOT NULL DEFAULT 'chronological' CHECK (feed_mode IN ('boosted', 'chronological', 'top')),
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_topic_interests (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic TEXT NOT NULL CHECK (topic IN ('llm', 'training', 'inference', 'agents', 'evals', 'hardware', 'safety', 'multimodal', 'code', 'science', 'data', 'interp', 'infra', 'research', 'career', 'tools', 'opinion', 'show', 'other')),
    PRIMARY KEY (user_id, topic)
);

CREATE TABLE IF NOT EXISTS user_hidden_flags (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    flag TEXT NOT NULL CHECK (flag IN ('promo-hard', 'promo-soft', 'hype-cycle', 'engagement-bait', 'karma-farm', 'ai-slop')),
    PRIMARY KEY (user_id, flag)
);

CREATE TABLE IF NOT EXISTS post_feedback (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    label TEXT NOT NULL CHECK (label IN ('ai-slop', 'promo', 'hype', 'low-effort', 'off-topic')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS admin_review_queue (
    post_id INTEGER PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
    reason TEXT NOT NULL,
    flagged_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_post_topics_topic_post ON post_topics(topic, post_id);
CREATE INDEX IF NOT EXISTS idx_post_flags_flag_post ON post_flags(flag, post_id);

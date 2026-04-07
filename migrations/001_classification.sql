-- Migration 001: Post classification and feed personalization tables
-- Apply manually: sqlite3 /var/lib/karpathytalk/karpathytalk.db < migrations/001_classification.sql
-- Safe to re-run (all statements use IF NOT EXISTS)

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

CREATE INDEX IF NOT EXISTS idx_post_topics_topic_post ON post_topics(topic, post_id);
CREATE INDEX IF NOT EXISTS idx_post_flags_flag_post ON post_flags(flag, post_id);

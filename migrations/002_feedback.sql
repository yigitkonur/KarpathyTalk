-- Migration 002: Post feedback and admin review queue
-- Apply manually: sqlite3 /var/lib/karpathytalk/karpathytalk.db < migrations/002_feedback.sql
-- Safe to re-run (all statements use IF NOT EXISTS)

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

package app

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// setupFeedBenchDB creates a test DB with 5000 posts, varied classifications,
// topics, flags, and a user with topic interests and hidden flags.
// Returns the app and user ID.
func setupFeedBenchDB(t testing.TB) (*App, int64) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "bench.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	app := &App{DB: db}

	_, err = db.Exec(`INSERT INTO users (github_id, username, display_name) VALUES (1, 'bench', 'Bench')`)
	if err != nil {
		t.Fatal(err)
	}
	userID := int64(1)
	for _, topic := range []string{"llm", "agents", "inference", "training", "code"} {
		db.Exec(`INSERT INTO user_topic_interests (user_id, topic) VALUES (?, ?)`, userID, topic)
	}
	db.Exec(`INSERT INTO user_hidden_flags (user_id, flag) VALUES (?, ?)`, userID, "promo-hard")
	db.Exec(`INSERT INTO user_hidden_flags (user_id, flag) VALUES (?, ?)`, userID, "ai-slop")

	now := time.Now()
	topics := []string{"llm", "training", "inference", "agents", "evals", "hardware", "safety", "code", "data", "research"}
	qualities := []string{"substantive", "average", "low"}
	positives := []string{"technical-depth", "lesson-learned", "paper-share", "code-release", "open-question", ""}
	flags := []string{"promo-hard", "promo-soft", "hype-cycle", "engagement-bait", "karma-farm", "ai-slop"}

	tx, _ := db.Begin()
	for i := 0; i < 5000; i++ {
		age := time.Duration(i*52) * time.Second
		createdAt := now.Add(-age)
		content := fmt.Sprintf("Post %d about %s", i, topics[i%len(topics)])
		html := "<p>" + content + "</p>"

		res, _ := tx.Exec(`
			INSERT INTO posts (author_id, content, content_html, created_at, like_count, repost_count, comment_count, revision_count)
			VALUES (1, ?, ?, ?, ?, ?, 0, 1)
		`, content, html, createdAt, i%20, i%5)
		postID, _ := res.LastInsertId()
		revRes, _ := tx.Exec(`INSERT INTO post_revisions (post_id, revision_number, content, content_html) VALUES (?, 1, ?, ?)`, postID, content, html)
		revID, _ := revRes.LastInsertId()
		tx.Exec(`UPDATE posts SET current_revision_id = ? WHERE id = ?`, revID, postID)

		if i%5 != 0 {
			q := qualities[i%len(qualities)]
			var pos *string
			if p := positives[i%len(positives)]; p != "" {
				pos = &p
			}
			tx.Exec(`INSERT INTO post_classifications (post_id, quality, positive_signal, confidence, classified_revision_id, classifier_version) VALUES (?, ?, ?, 0.85, ?, 'bench')`,
				postID, q, pos, revID)
		}

		if i%10 != 0 {
			tx.Exec(`INSERT INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, topics[i%len(topics)])
			if i%3 == 0 {
				tx.Exec(`INSERT OR IGNORE INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, topics[(i+3)%len(topics)])
			}
		}

		if i%10 == 0 {
			tx.Exec(`INSERT INTO post_flags (post_id, flag) VALUES (?, ?)`, postID, flags[i%len(flags)])
		}
	}
	tx.Commit()
	return app, userID
}

func TestBoostedFeedQueryTime(t *testing.T) {
	app, userID := setupFeedBenchDB(t)

	const samples = 100
	const maxP95 = 50 * time.Millisecond

	durations := make([]time.Duration, samples)
	for i := 0; i < samples; i++ {
		start := time.Now()
		ids, err := app.GetBoostedFeedPostIDs(userID, 50, 0)
		durations[i] = time.Since(start)
		if err != nil {
			t.Fatalf("GetBoostedFeedPostIDs: %v", err)
		}
		if i == 0 && len(ids) == 0 {
			t.Fatal("boosted feed returned 0 posts from 5000-post DB")
		}
	}

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[int(float64(samples)*0.95)]
	t.Logf("boosted feed p95: %v (limit: %v)", p95, maxP95)
	if p95 > maxP95 {
		t.Fatalf("p95 query time %v exceeds %v", p95, maxP95)
	}
}

func BenchmarkBoostedFeed(b *testing.B) {
	app, userID := setupFeedBenchDB(b)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ids, err := app.GetBoostedFeedPostIDs(userID, 50, 0)
		if err != nil {
			b.Fatal(err)
		}
		_ = ids
	}
}

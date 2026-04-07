package app

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func BenchmarkBoostedFeed(b *testing.B) {
	dbPath := filepath.Join(b.TempDir(), "bench.db")
	db, err := InitDB(dbPath)
	if err != nil {
		b.Fatalf("InitDB: %v", err)
	}
	b.Cleanup(func() { db.Close() })
	app := &App{DB: db}

	// Create test user with topic interests and hidden flags
	_, err = db.Exec(`INSERT INTO users (github_id, username, display_name) VALUES (1, 'bench', 'Bench')`)
	if err != nil {
		b.Fatal(err)
	}
	userID := int64(1)
	for _, topic := range []string{"llm", "agents", "inference", "training", "code"} {
		db.Exec(`INSERT INTO user_topic_interests (user_id, topic) VALUES (?, ?)`, userID, topic)
	}
	db.Exec(`INSERT INTO user_hidden_flags (user_id, flag) VALUES (?, ?)`, userID, "promo-hard")
	db.Exec(`INSERT INTO user_hidden_flags (user_id, flag) VALUES (?, ?)`, userID, "ai-slop")

	// Insert 5000 posts spread over 72 hours
	now := time.Now()
	topics := []string{"llm", "training", "inference", "agents", "evals", "hardware", "safety", "code", "data", "research"}
	qualities := []string{"substantive", "average", "low"}
	positives := []string{"technical-depth", "lesson-learned", "paper-share", "code-release", "open-question", ""}
	flags := []string{"promo-hard", "promo-soft", "hype-cycle", "engagement-bait", "karma-farm", "ai-slop"}

	tx, _ := db.Begin()
	for i := 0; i < 5000; i++ {
		age := time.Duration(i*52) * time.Second // spread over ~72h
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

		// Classify ~80% of posts
		if i%5 != 0 {
			q := qualities[i%len(qualities)]
			var pos *string
			if p := positives[i%len(positives)]; p != "" {
				pos = &p
			}
			tx.Exec(`INSERT INTO post_classifications (post_id, quality, positive_signal, confidence, classified_revision_id, classifier_version) VALUES (?, ?, ?, 0.85, ?, 'bench')`,
				postID, q, pos, revID)
		}

		// Topics for ~70%
		if i%10 != 0 {
			tx.Exec(`INSERT INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, topics[i%len(topics)])
			if i%3 == 0 {
				tx.Exec(`INSERT OR IGNORE INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, topics[(i+3)%len(topics)])
			}
		}

		// Flags for ~10%
		if i%10 == 0 {
			tx.Exec(`INSERT INTO post_flags (post_id, flag) VALUES (?, ?)`, postID, flags[i%len(flags)])
		}
	}
	tx.Commit()

	// Standard Go benchmark (mean ns/op)
	b.Run("mean", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			ids, err := app.GetBoostedFeedPostIDs(userID, false, 50, 0)
			if err != nil {
				b.Fatal(err)
			}
			_ = ids
		}
	})

	// P95 measurement
	b.Run("p95", func(b *testing.B) {
		const samples = 200
		durations := make([]time.Duration, samples)
		for i := 0; i < samples; i++ {
			start := time.Now()
			_, err := app.GetBoostedFeedPostIDs(userID, false, 50, 0)
			durations[i] = time.Since(start)
			if err != nil {
				b.Fatal(err)
			}
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p95 := durations[int(float64(samples)*0.95)]
		b.ReportMetric(float64(p95.Microseconds()), "p95-µs")
	})
}

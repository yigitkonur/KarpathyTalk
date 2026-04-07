package app

import (
	"testing"
)

func TestLoadTaxonomy(t *testing.T) {
	taxonomy := LoadTaxonomy()

	if len(taxonomy) != 19 {
		t.Fatalf("LoadTaxonomy() returned %d topics, want 19", len(taxonomy))
	}

	slugs := make(map[string]bool)
	for _, topic := range taxonomy {
		slugs[topic.Slug] = true
		if topic.DisplayName == "" {
			t.Fatalf("topic %q has empty display name", topic.Slug)
		}
		if topic.Description == "" {
			t.Fatalf("topic %q has empty description", topic.Slug)
		}
	}

	required := []string{
		"llm", "training", "inference", "agents", "evals", "hardware",
		"safety", "multimodal", "code", "science", "data", "interp",
		"infra", "research", "career", "tools", "opinion", "show", "other",
	}
	for _, slug := range required {
		if !slugs[slug] {
			t.Fatalf("missing required topic %q", slug)
		}
	}

	other, ok := GetTopic("other", taxonomy)
	if !ok {
		t.Fatal("GetTopic(\"other\") returned false")
	}
	if len(other.Keywords) != 0 {
		t.Fatalf("\"other\" topic has %d keywords, want 0", len(other.Keywords))
	}
}

func TestTagPostSingleTopic(t *testing.T) {
	taxonomy := LoadTaxonomy()

	tags := TagPost("I fine-tuned a model using LoRA on a custom dataset", taxonomy)
	if len(tags) == 0 {
		t.Fatal("TagPost returned empty")
	}
	if tags[0] != "training" {
		t.Fatalf("top tag = %q, want \"training\"", tags[0])
	}
}

func TestTagPostMultipleTopics(t *testing.T) {
	taxonomy := LoadTaxonomy()

	tags := TagPost("Built an agent with function calling that generates code using GPT", taxonomy)
	if len(tags) < 2 {
		t.Fatalf("TagPost returned %d tags, want at least 2", len(tags))
	}

	found := make(map[string]bool)
	for _, tag := range tags {
		found[tag] = true
	}
	// Should match at least agents and code
	if !found["agents"] {
		t.Errorf("expected \"agents\" in tags %v", tags)
	}
}

func TestTagPostMaxThree(t *testing.T) {
	taxonomy := LoadTaxonomy()

	// Post with keywords from many topics
	content := "fine-tuning GPT on a dataset for code generation, deployed on kubernetes with H100 GPUs, published the paper on arxiv"
	tags := TagPost(content, taxonomy)
	if len(tags) > 3 {
		t.Fatalf("TagPost returned %d tags, want at most 3", len(tags))
	}
}

func TestTagPostFallbackOther(t *testing.T) {
	taxonomy := LoadTaxonomy()

	tags := TagPost("Hello world, nice weather today", taxonomy)
	if len(tags) != 1 || tags[0] != "other" {
		t.Fatalf("TagPost = %v, want [\"other\"]", tags)
	}
}

func TestTagPostCaseInsensitive(t *testing.T) {
	taxonomy := LoadTaxonomy()

	tags := TagPost("Just got my new NVIDIA H100 GPU cluster running", taxonomy)
	found := make(map[string]bool)
	for _, tag := range tags {
		found[tag] = true
	}
	if !found["hardware"] {
		t.Fatalf("expected \"hardware\" in tags %v for uppercase GPU/NVIDIA/H100 content", tags)
	}
}

func TestTagPostWordBoundary(t *testing.T) {
	// "evaluative" is not a keyword — it should NOT match keyword "eval"
	// via word boundary, even though "eval" is a substring
	got := containsWord("the evaluative approach was interesting", "eval")
	if got {
		t.Fatal("containsWord matched \"eval\" inside \"evaluative\", want no match")
	}

	// But "eval" as a standalone word should match
	got = containsWord("we ran an eval on the model", "eval")
	if !got {
		t.Fatal("containsWord did not match standalone \"eval\"")
	}
}

func TestContainsWord(t *testing.T) {
	tests := []struct {
		text string
		word string
		want bool
	}{
		{"hello gpu world", "gpu", true},
		{"hello gpus world", "gpu", false}, // boundary: 's' follows
		{"gpu is great", "gpu", true},      // start of text
		{"i love gpu", "gpu", true},        // end of text
		{"gpu", "gpu", true},               // exact match
		{"no match here", "gpu", false},
		{"fine-tuning is fun", "fine-tuning", true},       // hyphenated
		{"the fine-tuning process", "fine-tuning", true},  // mid-sentence
		{"prefine-tuning", "fine-tuning", false},          // no boundary before
		{"using function calling here", "function calling", true}, // multi-word phrase
		{"malfunction calling", "function calling", true},         // phrase match (substring)
	}

	for _, tt := range tests {
		got := containsWord(tt.text, tt.word)
		if got != tt.want {
			t.Errorf("containsWord(%q, %q) = %v, want %v", tt.text, tt.word, got, tt.want)
		}
	}
}

func TestGetTopic(t *testing.T) {
	taxonomy := LoadTaxonomy()

	topic, ok := GetTopic("llm", taxonomy)
	if !ok {
		t.Fatal("GetTopic(\"llm\") returned false")
	}
	if topic.Slug != "llm" {
		t.Fatalf("topic.Slug = %q, want \"llm\"", topic.Slug)
	}

	_, ok = GetTopic("nonexistent", taxonomy)
	if ok {
		t.Fatal("GetTopic(\"nonexistent\") returned true")
	}
}

func TestTagNewPostIntegration(t *testing.T) {
	app := newTestApp(t)
	app.Taxonomy = LoadTaxonomy()

	user, err := app.UpsertUser(1, "tagger", "Tagger", "https://example.com/a.png")
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	postID, err := app.CreatePost(user.ID, "I fine-tuned Llama using LoRA for code generation", markdownHTML(t, "I fine-tuned Llama using LoRA for code generation"), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}

	app.TagNewPost(postID, "I fine-tuned Llama using LoRA for code generation")

	// Verify post_topics were written
	rows, err := app.DB.Query(`SELECT topic FROM post_topics WHERE post_id = ? ORDER BY topic`, postID)
	if err != nil {
		t.Fatalf("query post_topics: %v", err)
	}
	defer rows.Close()

	var topics []string
	for rows.Next() {
		var topic string
		if err := rows.Scan(&topic); err != nil {
			t.Fatalf("scan topic: %v", err)
		}
		topics = append(topics, topic)
	}
	if len(topics) == 0 {
		t.Fatal("no topics written to post_topics")
	}

	// Verify post_classifications was written
	var quality, version string
	var confidence float64
	err = app.DB.QueryRow(`
		SELECT quality, confidence, classifier_version
		FROM post_classifications WHERE post_id = ?
	`, postID).Scan(&quality, &confidence, &version)
	if err != nil {
		t.Fatalf("query post_classifications: %v", err)
	}
	if quality != "average" {
		t.Fatalf("quality = %q, want \"average\"", quality)
	}
	if confidence != 0.0 {
		t.Fatalf("confidence = %f, want 0.0", confidence)
	}
	if version != "keyword-v1" {
		t.Fatalf("classifier_version = %q, want \"keyword-v1\"", version)
	}
}

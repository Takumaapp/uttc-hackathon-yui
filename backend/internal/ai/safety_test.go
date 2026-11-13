package ai

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// safety がない答え（古い形・Gemini が返し忘れた）は ok になる
func TestParseDraftWithoutSafetyIsOK(t *testing.T) {
	d, err := parseDraft(goodAnswer, testMasters(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Safety.Level != SafetyOK || d.Safety.Reasons == nil || len(d.Safety.Reasons) != 0 || d.Safety.Note != "" {
		t.Errorf("safety: %+v", d.Safety)
	}
}

func withSafety(s string) string {
	return strings.TrimSuffix(goodAnswer, "}") + `,"safety":` + s + `}`
}

func TestValidateSafety(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantLevel  string
		wantReason []string
	}{
		{"ok clears reasons and note", `{"level":"ok","reasons":["other"],"note":"気のせい"}`, SafetyOK, []string{}},
		{"unknown level becomes ok", `{"level":"danger","reasons":["weapon_or_dangerous"],"note":"x"}`, SafetyOK, []string{}},
		{"unknown codes are dropped, duplicates removed", `{"level":"block","reasons":["used_underwear","made_up","used_underwear"],"note":"x"}`, SafetyBlock, []string{"used_underwear"}},
		{"caution with only unknown codes becomes other", `{"level":"caution","reasons":["made_up"],"note":"x"}`, SafetyCaution, []string{"other"}},
		{"block with only personal info is lowered to caution", `{"level":"block","reasons":["personal_info_visible"],"note":"x"}`, SafetyCaution, []string{"personal_info_visible"}},
		{"block with no reasons is lowered to caution", `{"level":"block","reasons":[],"note":"x"}`, SafetyCaution, []string{"other"}},
		{"block keeps blockable reason among others", `{"level":"block","reasons":["personal_info_visible","not_clothing"],"note":"x"}`, SafetyBlock, []string{"personal_info_visible", "not_clothing"}},
		{"caution counterfeit", `{"level":"caution","reasons":["counterfeit_suspected"],"note":"x"}`, SafetyCaution, []string{"counterfeit_suspected"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := parseDraft(withSafety(tt.raw), testMasters(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if d.Safety.Level != tt.wantLevel || !slices.Equal(d.Safety.Reasons, tt.wantReason) {
				t.Errorf("safety: %+v", d.Safety)
			}
			if tt.wantLevel == SafetyOK && d.Safety.Note != "" {
				t.Errorf("ok must have empty note: %q", d.Safety.Note)
			}
		})
	}
}

func TestSafetyNoteIsCleaned(t *testing.T) {
	long := strings.Repeat("あ", 300)
	d, _ := parseDraft(withSafety(`{"level":"caution","reasons":["other"],"note":"  `+long+`  "}`), testMasters(), nil)
	if n := len([]rune(d.Safety.Note)); n != maxSafetyNoteLength {
		t.Errorf("note length = %d", n)
	}
}

func TestSchemaAndPromptHaveSafety(t *testing.T) {
	schema := draftSchema(testMasters())
	props := schema["properties"].(map[string]any)
	if props["safety"] == nil || !slices.Contains(schema["required"].([]string), "safety") {
		t.Error("schema must require safety")
	}
	enum := props["safety"].(map[string]any)["properties"].(map[string]any)["reasons"].(map[string]any)["items"].(map[string]any)["enum"].([]string)
	if !slices.Equal(enum, safetyReasonCodes) {
		t.Errorf("reason enum: %v", enum)
	}
	if !strings.Contains(systemPrompt, "過剰に疑わない") || !strings.Contains(systemPromptVideo, "過剰に疑わない") {
		t.Error("prompts must tell the model not to over-flag")
	}
	if promptVersion != "listing_draft_photo_v5" {
		t.Errorf("promptVersion = %s", promptVersion)
	}
}

// block の下書きは ai_jobs に残り、本人の出品のときだけ「block」と読める（item が 422 にする）
func TestListingBlockedFromJob(t *testing.T) {
	e := newTestEnv()
	e.gen.json = withSafety(`{"level":"block","reasons":["used_underwear"],"note":"使用済みの下着は出品できません。"}`)
	photo := e.catalog.add(e.alice, "photo", "uploaded")
	res, err := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(photo), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Draft.Safety.Level != SafetyBlock {
		t.Fatalf("safety: %+v", res.Draft.Safety)
	}
	jc := NewJobChecker(e.repo)
	ctx := context.Background()
	if blocked, note, err := jc.ListingBlocked(ctx, e.alice, res.JobID); err != nil || !blocked || !strings.Contains(note, "下着") {
		t.Errorf("alice: %v %q %v", blocked, note, err)
	}
	if blocked, _, _ := jc.ListingBlocked(ctx, e.bob, res.JobID); blocked {
		t.Error("other user's job must not report blocked")
	}
	if blocked, _, _ := jc.ListingBlocked(ctx, e.alice, uuid.New()); blocked {
		t.Error("unknown job must not be blocked")
	}

	// caution・ok は止めない
	e.gen.json = withSafety(`{"level":"caution","reasons":["counterfeit_suspected"],"note":"x"}`)
	res2, _ := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(photo), nil)
	if blocked, _, _ := jc.ListingBlocked(ctx, e.alice, res2.JobID); blocked {
		t.Error("caution must not block")
	}
}

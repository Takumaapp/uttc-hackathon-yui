package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

type fakeVoiceMasters struct{}

func (fakeVoiceMasters) NormalizeMasters(context.Context) (NormalizeMasters, error) {
	return NormalizeMasters{
		Categories: []item.CodeName{{Code: "jacket", NameJa: "ジャケット"}, {Code: "pants", NameJa: "パンツ"}},
		Colors:     []item.CodeName{{Code: "black", NameJa: "ブラック"}, {Code: "red", NameJa: "レッド"}},
		Materials:  []item.CodeName{{Code: "leather", NameJa: "レザー"}},
	}, nil
}

const voiceGood = `{"transcript":"黒のジャケットで170cmくらい、1万円まで","categoryCode":"jacket","colorCodes":["black"],
"materialCodes":[],"genderTarget":"","heightCm":170,"conditionMin":null,"priceMin":null,"priceMax":10000,"keyword":""}`

const voiceEmpty = `{"transcript":"","categoryCode":null,"colorCodes":[],"materialCodes":[],"genderTarget":null,"heightCm":null,"conditionMin":null,"priceMin":null,"priceMax":null,"keyword":""}`

var voiceAudio = bytes.Repeat([]byte{1}, 2000)

func newVoice(gen *fakeGenerator) *VoiceSearcher {
	return NewVoiceSearcher(fakeVoiceMasters{}, gen)
}

func TestVoiceSearch(t *testing.T) {
	gen := &fakeGenerator{json: voiceGood}
	got, err := newVoice(gen).Search(context.Background(), "u1", "audio/webm;codecs=opus", voiceAudio)
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "ブラック・ジャケット・170cm前後・1万円まで" {
		t.Errorf("summary: %q", got.Summary)
	}
	f := got.Filters
	if *f.Category != "jacket" || f.Colors[0] != "black" || *f.Height != 170 || *f.PriceMax != 10000 || f.PriceMin != nil {
		t.Errorf("filters: %+v", f)
	}
	if len(gen.got.Images) != 1 || gen.got.Images[0].MIMEType != "audio/webm" {
		t.Errorf("audio part: %+v", gen.got.Images)
	}
}

func TestVoiceSearchSanitizes(t *testing.T) {
	gen := &fakeGenerator{json: `{"transcript":"x","categoryCode":"spaceship","colorCodes":["pink","red","red"],"materialCodes":["wool"],
"genderTarget":"unisex","heightCm":50,"conditionMin":9,"priceMin":8000,"priceMax":3000,"keyword":"  ナイキ   エアマックス "}`}
	got, err := newVoice(gen).Search(context.Background(), "u1", "audio/mp4", voiceAudio)
	if err != nil {
		t.Fatal(err)
	}
	f := got.Filters
	if f.Category != nil || len(f.Colors) != 1 || f.Colors[0] != "red" || len(f.Materials) != 0 || f.Gender != nil ||
		f.Height != nil || f.ConditionMin != nil || *f.PriceMin != 3000 || *f.PriceMax != 8000 || f.Keyword != "ナイキ エアマックス" {
		t.Errorf("filters: %+v", f)
	}
}

func TestVoiceSearchErrors(t *testing.T) {
	noCond := strings.Replace(voiceEmpty, `"transcript":""`, `"transcript":"えーっと"`, 1)
	tests := []struct {
		name  string
		gen   *fakeGenerator
		mime  string
		audio []byte
		want  error
	}{
		{"silence", &fakeGenerator{json: voiceEmpty}, "audio/webm", voiceAudio, ErrVoiceNotUnderstood},
		{"no conditions", &fakeGenerator{json: noCond}, "audio/webm", voiceAudio, ErrVoiceNotUnderstood},
		{"tiny clip", &fakeGenerator{json: voiceGood}, "audio/webm", []byte{1, 2}, ErrVoiceNotUnderstood},
		{"bad mime", &fakeGenerator{json: voiceGood}, "image/png", voiceAudio, ErrVoiceAudio},
		{"empty", &fakeGenerator{json: voiceGood}, "audio/webm", nil, ErrVoiceAudio},
		{"gemini down", &fakeGenerator{err: errGemini}, "audio/webm", voiceAudio, ErrUnavailable},
		{"bad json", &fakeGenerator{json: "oops"}, "audio/webm", voiceAudio, ErrUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newVoice(tt.gen).Search(context.Background(), "u1", tt.mime, tt.audio)
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
	if _, err := NewVoiceSearcher(fakeVoiceMasters{}, nil).Search(context.Background(), "u1", "audio/webm", voiceAudio); !errors.Is(err, ErrUnavailable) {
		t.Errorf("nil generator: %v", err)
	}
}

func TestVoiceSearchRateLimit(t *testing.T) {
	v := newVoice(&fakeGenerator{json: voiceGood})
	now := time.Now()
	v.now = func() time.Time { return now }
	for i := 0; i < voiceRatePerMinute; i++ {
		if _, err := v.Search(context.Background(), "u1", "audio/webm", voiceAudio); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := v.Search(context.Background(), "u1", "audio/webm", voiceAudio); !errors.Is(err, ErrVoiceRateLimited) {
		t.Fatalf("want rate limited, got %v", err)
	}
	if _, err := v.Search(context.Background(), "u2", "audio/webm", voiceAudio); err != nil {
		t.Errorf("other user must not be limited: %v", err)
	}
	now = now.Add(61 * time.Second)
	if _, err := v.Search(context.Background(), "u1", "audio/webm", voiceAudio); err != nil {
		t.Errorf("after a minute: %v", err)
	}
}

func TestYenWord(t *testing.T) {
	for in, want := range map[int]string{10000: "1万円", 30000: "3万円", 4500: "4,500円", 12000: "12,000円", 800: "800円"} {
		if got := yenWord(in); got != want {
			t.Errorf("yenWord(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestVoiceHandler(t *testing.T) {
	gen := &fakeGenerator{json: voiceGood}
	h := NewVoiceHandler(newVoice(gen))

	multipartBody := func(ct string, data []byte) (string, *bytes.Buffer) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		hdr := textproto.MIMEHeader{}
		hdr.Set("Content-Disposition", `form-data; name="audio"; filename="v.webm"`)
		hdr.Set("Content-Type", ct)
		p, _ := mw.CreatePart(hdr)
		_, _ = p.Write(data)
		_ = mw.Close()
		return mw.FormDataContentType(), &buf
	}
	run := func(uid, contentType string, body *bytes.Buffer) (int, map[string]any) {
		req := httptest.NewRequest("POST", "/api/ai/voice-search", body)
		req.Header.Set("Content-Type", contentType)
		if uid != "" {
			req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UID: uid}))
		}
		rec := httptest.NewRecorder()
		h.Search(rec, req)
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("not JSON: %q", rec.Body.String())
		}
		return rec.Code, got
	}
	code := func(m map[string]any) any {
		e, _ := m["error"].(map[string]any)
		return e["code"]
	}

	ct, b := multipartBody("audio/webm;codecs=opus", voiceAudio)
	if status, got := run("u1", ct, b); status != http.StatusOK || got["summary"] == "" || got["transcript"] == "" || got["filters"] == nil {
		t.Errorf("multipart ok: %d %v", status, got)
	}
	if status, got := run("u1", "audio/mp4", bytes.NewBuffer(voiceAudio)); status != http.StatusOK {
		t.Errorf("raw ok: %d %v", status, got)
	}
	if status, got := run("", "audio/mp4", bytes.NewBuffer(voiceAudio)); status != http.StatusUnauthorized || code(got) != "UNAUTHENTICATED" {
		t.Errorf("no login: %d %v", status, got)
	}
	if status, got := run("u1", "audio/mp4", bytes.NewBuffer(make([]byte, VoiceMaxAudioBytes+10))); status != http.StatusRequestEntityTooLarge || code(got) != "AUDIO_TOO_LARGE" {
		t.Errorf("too large raw: %d %v", status, got)
	}
	ct, b = multipartBody("audio/webm", make([]byte, VoiceMaxAudioBytes+10))
	if status, got := run("u1", ct, b); status != http.StatusRequestEntityTooLarge {
		t.Errorf("too large multipart: %d %v", status, got)
	}
	if status, got := run("u1", "text/plain", bytes.NewBuffer(voiceAudio)); status != http.StatusBadRequest || code(got) != "INVALID_AUDIO" {
		t.Errorf("bad type: %d %v", status, got)
	}
	gen.json = voiceEmpty
	if status, got := run("u1", "audio/mp4", bytes.NewBuffer(voiceAudio)); status != http.StatusUnprocessableEntity || code(got) != "VOICE_NOT_UNDERSTOOD" {
		t.Errorf("not understood: %d %v", status, got)
	}
	gen.err = errGemini
	if status, got := run("u1", "audio/mp4", bytes.NewBuffer(voiceAudio)); status != http.StatusBadGateway || code(got) != "AI_UNAVAILABLE" {
		t.Errorf("gemini down: %d %v", status, got)
	}
}

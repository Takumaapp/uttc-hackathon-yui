package ai

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// testMasters はテスト用のマスタ（本物の一部）。
func testMasters() item.Masters {
	outer, tops := "outerwear", "tops"
	return item.Masters{
		Categories: []item.Category{
			{Code: "outerwear", NameJa: "アウター"},
			{Code: "jacket", NameJa: "ジャケット", ParentCode: &outer},
			{Code: "tops", NameJa: "トップス"},
			{Code: "knit", NameJa: "ニット・セーター", ParentCode: &tops},
		},
		Colors: []item.ColorRef{
			{Code: "black", NameJa: "ブラック"}, {Code: "white", NameJa: "ホワイト"},
			{Code: "red", NameJa: "レッド"}, {Code: "multi", NameJa: "マルチカラー"},
		},
		Materials: []item.CodeName{{Code: "wool", NameJa: "ウール"}, {Code: "other", NameJa: "その他"}},
	}
}

// fakeRepository は ai_jobs の偽物。
type fakeRepository struct {
	jobs     map[uuid.UUID]*Job
	starts   []JobStart
	finishes []JobFinish
	recent   int // CountRecentJobs が返す数
}

func newFakeRepository() *fakeRepository { return &fakeRepository{jobs: map[uuid.UUID]*Job{}} }

func (f *fakeRepository) CreateJob(_ context.Context, j JobStart) (uuid.UUID, error) {
	id := uuid.New()
	uid := j.UserID
	f.jobs[id] = &Job{ID: id, UserID: &uid, JobType: j.JobType, Status: StatusRunning}
	f.starts = append(f.starts, j)
	return id, nil
}

func (f *fakeRepository) FinishJob(_ context.Context, j JobFinish) error {
	f.jobs[j.ID].Status = j.Status
	f.jobs[j.ID].Output = j.Output
	now := time.Now()
	f.jobs[j.ID].FinishedAt = &now
	f.finishes = append(f.finishes, j)
	return nil
}

func (f *fakeRepository) CountRecentJobs(context.Context, uuid.UUID, string, time.Time) (int, error) {
	return f.recent, nil
}

func (f *fakeRepository) GetJob(_ context.Context, id uuid.UUID) (Job, bool, error) {
	j, ok := f.jobs[id]
	if !ok {
		return Job{}, false, nil
	}
	return *j, true, nil
}

// fakeUsers は「uid → ユーザー ID」の偽物。
type fakeUsers map[string]uuid.UUID

func (f fakeUsers) UserIDByFirebaseUID(_ context.Context, uid string) (uuid.UUID, bool, error) {
	id, ok := f[uid]
	return id, ok, nil
}

// fakeCatalog は item モジュールの偽物（マスタと写真の行）。
type fakeCatalog struct {
	media map[uuid.UUID]item.Media
}

func (f *fakeCatalog) Masters(context.Context) (item.Masters, error) { return testMasters(), nil }

func (f *fakeCatalog) MediaByIDs(_ context.Context, ids []uuid.UUID) ([]item.Media, error) {
	var out []item.Media
	for _, id := range ids {
		if m, ok := f.media[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// add は写真（または動画）の行を 1 つ置く。
func (f *fakeCatalog) add(owner uuid.UUID, mediaType, status string) uuid.UUID {
	id := uuid.New()
	f.media[id] = item.Media{ID: id, OwnerID: owner, Type: mediaType, UploadStatus: status, ContentType: "image/jpeg",
		StoragePath: "media/" + owner.String() + "/" + id.String() + ".jpg"}
	return id
}

// fakeStore はどの写真も読める置き場所の偽物。
type fakeStore struct{ reads []string }

func (s *fakeStore) Read(_ context.Context, key string, _ int64) ([]byte, error) {
	s.reads = append(s.reads, key)
	if key == "" {
		return nil, storage.ErrNotFound
	}
	return []byte("jpeg"), nil
}

// fakeGenerator は Gemini の偽物。決めた答え（またはエラー）を返し、渡されたものを覚える。
type fakeGenerator struct {
	json string
	err  error
	got  gemini.Request
}

func (g *fakeGenerator) Model() string { return "fake-flash" }

func (g *fakeGenerator) GenerateJSON(_ context.Context, req gemini.Request) (gemini.Result, error) {
	g.got = req
	if g.err != nil {
		return gemini.Result{}, g.err
	}
	return gemini.Result{JSON: g.json, InputTokens: 1500, OutputTokens: 300, ModelVersion: "fake-flash-001"}, nil
}

var errGemini = errors.New("gemini 503")

// goodAnswer はマスタに合った、ふつうの Gemini の答え。
const goodAnswer = `{"title":"黒 ウール ジャケット M","description":"・黒のジャケットです\n・写真で状態をご確認ください。",
"categoryCode":"jacket","colorCode":"black","containedColorCodes":[],"materialCode":"wool","brand":"","sizeLabel":"M",
"condition":3,"conditionReason":"目立つ傷は見当たりません","genderTarget":"mens","fitHeightMin":165,"fitHeightMax":175,
"suggestedPrice":4780,"confidence":{"categoryCode":"high","colorCode":"high","materialCode":"low","brand":"low",
"sizeLabel":"high","condition":"medium","genderTarget":"medium","fitHeight":"medium"}}`

// testEnv はテストでよく使う部品一式（alice・bob が登録済み）。
type testEnv struct {
	repo    *fakeRepository
	catalog *fakeCatalog
	store   *fakeStore
	gen     *fakeGenerator
	uc      *Usecase
	alice   uuid.UUID
	bob     uuid.UUID
}

func newTestEnv() *testEnv {
	e := &testEnv{repo: newFakeRepository(), catalog: &fakeCatalog{media: map[uuid.UUID]item.Media{}}, store: &fakeStore{},
		gen: &fakeGenerator{json: goodAnswer}, alice: uuid.New(), bob: uuid.New()}
	e.uc = NewUsecase(e.repo, fakeUsers{"uid-alice": e.alice, "uid-bob": e.bob}, e.catalog, e.store, e.gen)
	return e
}

package item

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// いいね・保存・閲覧の偽物（fakeRepository に足す）。likes などはこのファイルの map に持つ。

type reactionKey struct{ user, item uuid.UUID }

type fakeReactions struct {
	targets map[uuid.UUID]ReactionTarget
	likes   map[reactionKey]bool
	saves   map[reactionKey]bool
	views   map[reactionKey]int // 「今日はじめて」を返した回数
	viewDay map[reactionKey]bool
}

func (f *fakeRepository) reactions() *fakeReactions {
	if f.react == nil {
		f.react = &fakeReactions{
			targets: map[uuid.UUID]ReactionTarget{}, likes: map[reactionKey]bool{}, saves: map[reactionKey]bool{},
			views: map[reactionKey]int{}, viewDay: map[reactionKey]bool{},
		}
	}
	return f.react
}

func (f *fakeRepository) ReactionTarget(_ context.Context, id uuid.UUID) (ReactionTarget, error) {
	t, ok := f.reactions().targets[id]
	if !ok {
		return ReactionTarget{}, ErrNotFound
	}
	return t, nil
}

func (f *fakeRepository) AddLike(_ context.Context, userID, itemID uuid.UUID) (bool, error) {
	k := reactionKey{userID, itemID}
	if f.reactions().likes[k] {
		return false, nil
	}
	f.reactions().likes[k] = true
	return true, nil
}

func (f *fakeRepository) RemoveLike(_ context.Context, userID, itemID uuid.UUID) error {
	delete(f.reactions().likes, reactionKey{userID, itemID})
	return nil
}

func (f *fakeRepository) CountLikes(_ context.Context, itemID uuid.UUID) (int, error) {
	n := 0
	for k := range f.reactions().likes {
		if k.item == itemID {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepository) AddSave(_ context.Context, userID, itemID uuid.UUID) (bool, error) {
	k := reactionKey{userID, itemID}
	if f.reactions().saves[k] {
		return false, nil
	}
	f.reactions().saves[k] = true
	return true, nil
}

func (f *fakeRepository) RemoveSave(_ context.Context, userID, itemID uuid.UUID) error {
	delete(f.reactions().saves, reactionKey{userID, itemID})
	return nil
}

// TouchView は同じ人・同じ商品なら 1 回目だけ true（偽物では「1 日」を「ずっと」とみなす）。
func (f *fakeRepository) TouchView(_ context.Context, itemID, userID uuid.UUID) (bool, error) {
	k := reactionKey{userID, itemID}
	if f.reactions().viewDay[k] {
		return false, nil
	}
	f.reactions().viewDay[k] = true
	f.reactions().views[k]++
	return true, nil
}

// AddFeedView は閲覧数だけを 1 にする（すでに見ていればそのまま。「今日見た」の印はつけない）。
func (f *fakeRepository) AddFeedView(_ context.Context, itemID, userID uuid.UUID) error {
	k := reactionKey{userID, itemID}
	if f.reactions().views[k] == 0 {
		f.reactions().views[k] = 1
	}
	return nil
}

func (f *fakeRepository) ListReacted(_ context.Context, kind string, userID uuid.UUID, _ *Cursor, limit int) ([]Summary, error) {
	set := f.reactions().likes
	if kind == reactionSave {
		set = f.reactions().saves
	}
	var out []Summary
	for k := range set {
		if k.user == userID {
			out = append(out, Summary{ID: k.item})
		}
	}
	slices.SortFunc(out, func(a, b Summary) int { return compareUUID(a.ID, b.ID) })
	return out[:min(len(out), limit)], nil
}

func compareUUID(a, b uuid.UUID) int {
	return slices.Compare(a[:], b[:])
}

// fakeRecorder は需要ログの偽物。頼まれた中身を覚えておく。
type fakeRecorder struct {
	mu       sync.Mutex
	searches []demand.SearchEvent
	items    []demand.ItemEvent
}

func (f *fakeRecorder) RecordSearch(_ context.Context, ev demand.SearchEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, ev)
	return true, nil
}

func (f *fakeRecorder) RecordItemEvent(_ context.Context, ev demand.ItemEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, ev)
	return true, nil
}

// fakeNormalizer はキーワードの正規化の偽物（決めておいた結果を返す）。
type fakeNormalizer struct {
	result Normalization
	err    error
	gotKey string
	gotUID *uuid.UUID
}

func (f *fakeNormalizer) Normalize(_ context.Context, userID *uuid.UUID, keyword string) (Normalization, error) {
	f.gotKey, f.gotUID = keyword, userID
	return f.result, f.err
}

// fakeProfiles は身長・性別の偽物。
type fakeProfiles map[uuid.UUID]struct {
	height *int
	gender string
}

func (f fakeProfiles) BodyProfile(_ context.Context, id uuid.UUID) (*int, string, bool, error) {
	p, ok := f[id]
	return p.height, p.gender, ok, nil
}

// VideoFeed は動画フィードの偽物。feed に置いた行を、渡された条件ごと覚えて返す。
func (f *fakeRepository) VideoFeed(_ context.Context, p FeedParams) ([]feedRow, error) {
	f.lastFeed = p
	return f.feed[:min(len(f.feed), p.Limit)], nil
}

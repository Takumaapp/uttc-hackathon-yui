package dm

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/notification"
)

// DM の AI 自動回答と「出品者本人にも聞く」（段階 2。migration 008）。
//
//   - 買い手がメッセージを送ったら、保存（コミット）したあとに裏で AutoAnswerer に聞く（送信は待たせない・失敗しても送信は成功）。
//     答えられる（商品のデータだけで答えがわかる）ときだけ、AI のメッセージ（sender_kind = 'ai'、sender_id = 出品者）を入れる。
//     答えられないときは何も入れない（出品者が答える。「出品者に確認してください」と毎回出すとうるさいため）。
//   - AI のメッセージは出品者の未読に数えない（未読は「sender_id が自分以外」なので自然に外れる）・通知も出さない。
//   - 買い手が「出品者本人にも聞く」を押したら、そのメッセージに escalated_at を入れて出品者に通知する（同じメッセージで 1 回だけ）。

// 送り手の種類（dm_messages.sender_kind）。
const (
	SenderUser = "user"
	SenderAI   = "ai"
)

const autoAnswerTimeout = 25 * time.Second // 裏で答えを作る時間の上限

// ItemFacts は AI が答えてよい材料（商品そのもののデータだけ）。
type ItemFacts struct {
	Title, Description, Status, Category, Color, Material, Size, Brand, ShippingMethod, GenderTarget string
	Condition                                                                                        int
	Price                                                                                            *int
	FitHeightMin, FitHeightMax                                                                       *int
	PriceNegotiation                                                                                 string // none / ok
	PriceNegotiationMin                                                                              *int
}

// AutoQuestion は AI に聞くこと。
type AutoQuestion struct {
	BuyerID  uuid.UUID
	ThreadID uuid.UUID
	Item     ItemFacts
	Question string
}

// AutoAnswer は AI の答え。Answer が false なら何も入れない。
type AutoAnswer struct {
	Answer bool
	Body   string
}

// AutoAnswerer は買い手の質問に、商品のデータから答えられるかを決めて答えるもの（ai モジュールが満たす）。
type AutoAnswerer interface {
	Answer(ctx context.Context, q AutoQuestion) (AutoAnswer, error)
}

// aiRepository は AI の自動回答で DB に頼むこと（PostgresRepository が満たす）。
type aiRepository interface {
	ItemFacts(ctx context.Context, itemID uuid.UUID) (ItemFacts, error)
	CreateAIMessage(ctx context.Context, threadID, sellerID uuid.UUID, body string) (Message, error)
	GetMessage(ctx context.Context, threadID, messageID uuid.UUID) (Message, error)
	EscalateMessage(ctx context.Context, threadID, messageID uuid.UUID) (Message, error)
}

// UseAutoAnswer は AI の自動回答を使う（main.go で呼ぶ。呼ばなければ自動回答しない）。
func (u *Usecase) UseAutoAnswer(a AutoAnswerer) {
	u.auto = a
}

// afterBuyerMessage は買い手のメッセージが保存されたあとに呼ぶ。裏で AI に答えを作らせる。
func (u *Usecase) afterBuyerMessage(rec Record, me uuid.UUID, msg Message) {
	if u.auto == nil || me != rec.Buyer.ID {
		return
	}
	u.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), autoAnswerTimeout)
		defer cancel()
		if err := u.autoAnswer(ctx, rec, msg); err != nil {
			slog.WarnContext(ctx, "dm auto answer failed", "err", err, "threadId", rec.ID)
		}
	})
}

func (u *Usecase) autoAnswer(ctx context.Context, rec Record, msg Message) error {
	repo, ok := u.repo.(aiRepository)
	if !ok {
		return nil
	}
	facts, err := repo.ItemFacts(ctx, rec.Item.ID)
	if err != nil {
		return fmt.Errorf("item facts: %w", err)
	}
	ans, err := u.auto.Answer(ctx, AutoQuestion{BuyerID: rec.Buyer.ID, ThreadID: rec.ID, Item: facts, Question: msg.Body})
	if err != nil {
		return err
	}
	if !ans.Answer || ans.Body == "" {
		return nil
	}
	if _, err := repo.CreateAIMessage(ctx, rec.ID, rec.Seller.ID, truncateBody(ans.Body)); err != nil {
		return fmt.Errorf("create ai message: %w", err)
	}
	return nil
}

func truncateBody(s string) string {
	r := []rune(s)
	if len(r) > maxBodyLength {
		return string(r[:maxBodyLength])
	}
	return s
}

// Escalate は「出品者本人にも聞く」（POST /api/dm-threads/{threadId}/messages/{messageId}/escalate）。
// そのスレッドの買い手だけが押せる（出品者は 403、ほかの人は 404）。AI のメッセージでなければ 404。
// 何度押しても同じ（通知は 1 回だけ）。
func (u *Usecase) Escalate(ctx context.Context, uid, threadID, messageID string) (Message, error) {
	me, rec, err := u.load(ctx, uid, threadID)
	if err != nil {
		return Message{}, err
	}
	if me != rec.Buyer.ID {
		return Message{}, ErrOnlyBuyerCanEscalate
	}
	mid, err := uuid.Parse(messageID)
	if err != nil {
		return Message{}, ErrNotFound
	}
	repo, ok := u.repo.(aiRepository)
	if !ok {
		return Message{}, ErrNotFound
	}
	cur, err := repo.GetMessage(ctx, rec.ID, mid)
	if err != nil {
		return Message{}, err
	}
	if cur.SenderKind != SenderAI {
		return Message{}, ErrNotFound
	}
	var msg Message
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if msg, err = repo.EscalateMessage(ctx, rec.ID, mid); err != nil {
			return err
		}
		return u.notify.Notify(ctx, notification.New{
			UserID:    rec.Seller.ID,
			Type:      notification.TypeDMEscalation,
			Title:     "購入希望者があなたの回答を待っています",
			Body:      fmt.Sprintf("「%s」の質問に AI が回答しました。購入希望者が本人の回答を待っています", truncate(rec.Item.Title, notifyItemTitleLength)),
			LinkPath:  LinkPath(rec.ID),
			Payload:   map[string]any{"threadId": rec.ID.String(), "itemId": rec.Item.ID.String(), "messageId": mid.String()},
			DedupeKey: "dm_escalation:" + mid.String(),
		})
	})
	return msg, err
}

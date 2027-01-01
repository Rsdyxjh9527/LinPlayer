package localmedia

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestApplyServerMetaKeepsManualRating(t *testing.T) {
	m := &MovieItem{Code: "MIDV-236", Title: "【MIDV-236】大切な彼女が", Rating: 4.57, ManualRating: true}
	applyServerMeta(m, &ServerJavMeta{
		Title: "MIDV-236 中文标题", Overview: "中文简介", Rating: 4.71,
		Genres: []string{"痴女"}, Studio: "ムーディーズ", Actors: []string{"七沢みあ"},
	})
	if m.Rating != 4.57 {
		t.Fatalf("manual rating overwritten: %v", m.Rating)
	}
	if m.Title != "【MIDV-236】中文标题" || m.Overview != "中文简介" {
		t.Fatalf("title/overview not filled: %q %q", m.Title, m.Overview)
	}
	if m.Studios[0].Name != "MOODYZ" || len(m.People) != 1 {
		t.Fatalf("studio/people: %+v %+v", m.Studios, m.People)
	}
}

func TestTranslateJavFields(t *testing.T) {
	mgr := &ScanManager{TranslateTexts: func(ctx context.Context, texts []string) ([]string, error) {
		out := make([]string, len(texts))
		for i := range texts {
			out[i] = "译文"
		}
		return out, nil
	}}
	m := &MovieItem{
		Code: "MIDV-236", Title: "【MIDV-236】大切な彼女がクラスのDQN達に",
		Genres:  []string{"高清", "數位馬賽克", "第一人稱攝影"},
		Studios: []StudioInfo{{Name: "ムーディーズ"}},
		People:  []PersonCredit{{Name: "七沢みあ", Type: "Actor"}},
	}
	if !mgr.translateJavFields(context.Background(), m) {
		t.Fatal("expected change")
	}
	if m.Title != "【MIDV-236】译文" {
		t.Fatalf("title %q", m.Title)
	}
	if m.Genres[0] != "高清" || m.Genres[1] != "译文" || m.Tags[2] != m.Genres[2] {
		t.Fatalf("genres %q tags %q", m.Genres, m.Tags)
	}
	if m.Studios[0].Name != "MOODYZ" {
		t.Fatalf("studio mapping first: %q", m.Studios[0].Name)
	}
	if m.People[0].Name != "七沢みあ" {
		t.Fatal("actor name must not be translated")
	}
}

func TestEnrichJavItemServerDownDegrades(t *testing.T) {
	store := NewStore(t.TempDir())
	mgr := &ScanManager{
		Store: store,
		ServerMeta: func(ctx context.Context, code string) (*ServerJavMeta, error) {
			return nil, errors.New("connection refused")
		},
		TranslateTexts: func(ctx context.Context, texts []string) ([]string, error) {
			out := make([]string, len(texts))
			for i := range texts {
				out[i] = "中文标题"
			}
			return out, nil
		},
	}
	store.MutateIndex("115://1", func(idx *MediaIndex) {
		idx.Movies["jav:MIDV-236"] = &MovieItem{
			ID: "jav:MIDV-236", Code: "MIDV-236",
			Title: "【MIDV-236】大切な彼女が", PosterURL: "https://pics.dmm.co.jp/x.jpg",
		}
	})
	mgr.enrichJavItem(context.Background(), "115://1", "jav:MIDV-236", "MIDV-236")
	var got *MovieItem
	store.WithReadIndex("115://1", func(idx *MediaIndex) { got = idx.Movies["jav:MIDV-236"] })
	if got.Title != "【MIDV-236】中文标题" {
		t.Fatalf("translation should still apply when server down: %q", got.Title)
	}
	if got.ServerMetaCheckedAt != 0 {
		t.Fatal("unreachable server must not mark checked (retry next scan)")
	}
}

func TestJavMetaCompleteRatingOverviewGate(t *testing.T) {
	m := &MovieItem{Title: "【SSIS-573】中文标题", PosterURL: "https://pics.dmm.co.jp/x.jpg"}
	if javMetaComplete(m) {
		t.Fatal("missing rating/overview and never checked = incomplete")
	}
	m.ServerMetaCheckedAt = time.Now().Unix()
	if !javMetaComplete(m) {
		t.Fatal("checked within TTL = complete for now")
	}
	m.ServerMetaCheckedAt = time.Now().Add(-48 * time.Hour).Unix()
	if javMetaComplete(m) {
		t.Fatal("checked long ago = retry")
	}
	m.Rating, m.Overview = 4.58, "简介"
	if !javMetaComplete(m) {
		t.Fatal("rating+overview filled = complete")
	}
}

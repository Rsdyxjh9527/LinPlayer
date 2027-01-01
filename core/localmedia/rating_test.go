package localmedia

import (
	"context"
	"testing"

	"linplayer/core/emby"
)

func javTestIndex() *MediaIndex {
	idx := NewMediaIndex("115://1")
	idx.Movies[JavItemID("SSIS-573")] = &MovieItem{
		ID:           JavItemID("SSIS-573"),
		Code:         "SSIS-573",
		Category:     "三上悠亚",
		Title:        "【SSIS-573】测试标题",
		PremiereDate: "2023-01-01",
		Year:         2023,
		Genres:       []string{"痴女"},
		Tags:         []string{"痴女"},
		Studios:      []StudioInfo{{Name: "S1"}},
		People: []PersonCredit{
			{Name: "导演甲", Type: "Director"},
			{Name: "三上悠亚", Type: "Actor"},
		},
		PosterURL: "https://example.invalid/p.jpg",
	}
	idx.Movies[JavItemID("ABP-984")] = &MovieItem{
		ID:       JavItemID("ABP-984"),
		Code:     "ABP-984",
		Category: "凉森玲梦",
		Title:    "【ABP-984】另一部",
		Genres:   []string{"苗条"},
		Tags:     []string{"苗条"},
		Studios:  []StudioInfo{{Name: "Prestige"}},
		People:   []PersonCredit{{Name: "凉森玲梦", Type: "Actor"}},
	}
	idx.Movies[JavItemID("START-696")] = &MovieItem{
		ID:       JavItemID("START-696"),
		Code:     "START-696",
		Category: "三上悠亚",
		Title:    "【START-696】第三部",
		People:   []PersonCredit{{Name: "三上悠亚", Type: "Actor"}},
	}
	return idx
}

func TestSetRatingManualAndClear(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SaveIndex("115://1", javTestIndex()); err != nil {
		t.Fatal(err)
	}
	saved, manual, err := SetRating(store, "115://1", JavItemID("SSIS-573"), 4.567)
	if err != nil || saved != 4.57 || !manual {
		t.Fatalf("SetRating = %v %v %v", saved, manual, err)
	}
	// 重刮写元数据不覆盖手动分
	store.MutateIndex("115://1", func(idx *MediaIndex) {
		applyJavMeta(idx.Movies[JavItemID("SSIS-573")], &JavMeta{
			Code: "SSIS-573", Title: "新标题", Genres: []string{"新标签"},
		})
	})
	m := store.LoadIndex("115://1").Movies[JavItemID("SSIS-573")]
	if m.Rating != 4.57 || !m.ManualRating {
		t.Fatalf("manual rating overwritten: %+v", m)
	}
	// 清除
	saved, manual, err = SetRating(store, "115://1", JavItemID("SSIS-573"), 0)
	if err != nil || saved != 0 || manual {
		t.Fatalf("clear = %v %v %v", saved, manual, err)
	}
	if _, _, err := SetRating(store, "115://1", JavItemID("SSIS-573"), 5.5); err == nil {
		t.Fatal("rating >5 should fail")
	}
	if _, _, err := SetRating(store, "115://1", "jav:NOPE-000", 3); err == nil {
		t.Fatal("missing item should fail")
	}
}

func TestJavDetailAndFiltersPassthrough(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SaveIndex("115://1", javTestIndex()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetRating(store, "115://1", JavItemID("SSIS-573"), 4.71); err != nil {
		t.Fatal(err)
	}
	ad := NewAdapter(store, nil)
	sess := &emby.Session{Server: "115://1"}

	d, err := ad.Detail(context.Background(), sess, JavItemID("SSIS-573"), false)
	if err != nil {
		t.Fatal(err)
	}
	if d.Code != "SSIS-573" || d.Category != "三上悠亚" || d.PremiereDate != "2023-01-01" ||
		!d.ManualRating || d.Rating == nil || *d.Rating != 4.71 {
		t.Fatalf("detail passthrough: %+v", d)
	}
	if len(d.People) != 2 || len(d.Tags) != 1 || len(d.Studios) != 1 {
		t.Fatalf("detail people/tags/studios: %+v", d)
	}

	f, err := ad.FiltersOf(context.Background(), sess, ViewMovies)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Categories) != 2 || f.Categories[0] != "三上悠亚" {
		t.Fatalf("categories by count: %v", f.Categories)
	}
	if len(f.People) != 2 || f.People[0] != "三上悠亚" {
		t.Fatalf("people by count (director excluded): %v", f.People)
	}

	page, err := ad.Items(context.Background(), sess, ViewMovies, &emby.ItemQuery{
		Categories: []string{"三上悠亚"},
	})
	if err != nil || page.Total != 2 {
		t.Fatalf("category filter: %+v err=%v", page, err)
	}
	page, err = ad.Items(context.Background(), sess, ViewMovies, &emby.ItemQuery{
		People: []string{"凉森玲梦"},
	})
	if err != nil || page.Total != 1 || page.Items[0].Code != "ABP-984" {
		t.Fatalf("people filter: %+v err=%v", page, err)
	}
	page, err = ad.Items(context.Background(), sess, ViewMovies, &emby.ItemQuery{
		Tags: []string{"痴女"}, Studios: []string{"S1"},
	})
	if err != nil || page.Total != 1 {
		t.Fatalf("tag+studio filter: %+v err=%v", page, err)
	}
}

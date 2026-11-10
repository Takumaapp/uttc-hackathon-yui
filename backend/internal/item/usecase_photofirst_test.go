package item

import "testing"

func TestPhotoFirst(t *testing.T) {
	items := []Summary{{Title: "a"}, {Title: "b", ThumbnailPath: "x"}, {Title: "c"}, {Title: "d", ThumbnailPath: "y"}, {Title: "e", ThumbnailPath: "z"}}
	photoFirst(items)
	got := ""
	for _, it := range items {
		got += it.Title
	}
	if got != "bdeac" { // 写真あり（元の順）→ 写真なし（元の順）
		t.Errorf("photoFirst: %s", got)
	}
}

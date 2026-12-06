package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func add(t *testing.T, s *Store, name, kind string, taken int64) int64 {
	t.Helper()
	m := &Media{SHA256: strings.Repeat("a", 60) + name, Kind: kind, Ext: "jpg", Mime: "image/jpeg", OrigName: name, Size: 10, Width: 100, Height: 50, Status: "ready", TakenAt: &taken}
	id, err := s.InsertMedia(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestListSortAndFilter(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a := add(t, s, "a.jpg", "image", 300)
	b := add(t, s, "b.jpg", "image", 100)
	c := add(t, s, "c.mp4", "video", 200)
	items, total, err := s.ListMedia(ctx, ListParams{View: "all", Sort: "taken", Dir: "desc", Limit: 10})
	if err != nil || total != 3 || items[0].ID != a || items[2].ID != b {
		t.Fatalf("taken desc: %v total=%d items=%+v", err, total, items)
	}
	items, _, _ = s.ListMedia(ctx, ListParams{View: "all", Sort: "taken", Dir: "asc", Limit: 10})
	if items[0].ID != b {
		t.Errorf("taken asc should start with the oldest")
	}
	if items, total, _ = s.ListMedia(ctx, ListParams{View: "videos", Limit: 10}); total != 1 || items[0].ID != c {
		t.Errorf("videos view wrong: %+v", items)
	}
	if _, total, _ = s.ListMedia(ctx, ListParams{View: "all", Limit: 2, Offset: 2}); total != 3 {
		t.Errorf("total must ignore paging, got %d", total)
	}
}

func TestTrashRestoreFavoriteTags(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a, b := add(t, s, "a.jpg", "image", 1), add(t, s, "b.jpg", "image", 2)
	if err := s.Trash(ctx, []int64{a}); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.ListMedia(ctx, ListParams{View: "all", Limit: 10}); n != 1 {
		t.Errorf("trashed item must leave the library view, got %d", n)
	}
	if _, n, _ := s.ListMedia(ctx, ListParams{View: "trash", Limit: 10}); n != 1 {
		t.Errorf("trash view should show it")
	}
	s.Restore(ctx, []int64{a})
	if _, n, _ := s.ListMedia(ctx, ListParams{View: "all", Limit: 10}); n != 2 {
		t.Errorf("restore failed")
	}
	fav := true
	if err := s.PatchMeta(ctx, []int64{b}, MetaPatch{Favorite: &fav}, ""); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.ListMedia(ctx, ListParams{View: "favorites", Limit: 10}); n != 1 {
		t.Errorf("favorites view wrong")
	}
	if err := s.ApplyTags(ctx, []int64{a, b}, []string{"Beach", " sunset ", "beach"}, nil); err != nil {
		t.Fatal(err)
	}
	tags, _ := s.TagsOfMedia(ctx, a)
	if len(tags) != 2 {
		t.Errorf("tags should be normalised and de-duplicated, got %+v", tags)
	}
	ids, _ := s.FTSIDs(ctx, "sunset", 10)
	if len(ids) != 2 {
		t.Errorf("full-text search should find tagged items, got %v", ids)
	}
	s.ApplyTags(ctx, []int64{a}, nil, []string{"sunset"})
	if ids, _ = s.FTSIDs(ctx, "sunset", 10); len(ids) != 1 {
		t.Errorf("FTS must follow tag removal, got %v", ids)
	}
}

func TestTitleTemplateAndShift(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a, b := add(t, s, "a.jpg", "image", 1000), add(t, s, "b.jpg", "image", 2000)
	if err := s.PatchMeta(ctx, []int64{a, b}, MetaPatch{}, "Trip {nn}"); err != nil {
		t.Fatal(err)
	}
	ma, _ := s.GetMedia(ctx, a)
	mb, _ := s.GetMedia(ctx, b)
	if ma.Title != "Trip 01" || mb.Title != "Trip 02" {
		t.Errorf("template numbering wrong: %q %q", ma.Title, mb.Title)
	}
	shift := int64(3600)
	s.PatchMeta(ctx, []int64{a}, MetaPatch{ShiftSecs: &shift}, "")
	if ma, _ = s.GetMedia(ctx, a); *ma.TakenAt != 4600 || ma.SortTS != 4600 {
		t.Errorf("date shift wrong: %v %v", *ma.TakenAt, ma.SortTS)
	}
}

func TestAlbumsNestingOrderAndCycles(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a, b, c := add(t, s, "a.jpg", "image", 1), add(t, s, "b.jpg", "image", 2), add(t, s, "c.jpg", "image", 3)
	root, _ := s.CreateAlbum(ctx, "Root", "", nil)
	child, _ := s.CreateAlbum(ctx, "Child", "", &root)
	if n, err := s.AddToAlbum(ctx, root, []int64{a, b, c, a}); err != nil || n != 3 {
		t.Fatalf("add (dedupe): n=%d err=%v", n, err)
	}
	if err := s.PatchAlbum(ctx, root, AlbumPatch{ParentID: &child}); err == nil {
		t.Error("moving an album into its own child must fail (cycle)")
	}
	sortManual := "manual"
	s.PatchAlbum(ctx, root, AlbumPatch{Sort: &sortManual})
	if err := s.SetAlbumOrder(ctx, root, []int64{c, a, b}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := s.ListMedia(ctx, ListParams{AlbumID: root, Sort: "manual", Limit: 10})
	if len(items) != 3 || items[0].ID != c || items[1].ID != a || items[2].ID != b {
		t.Errorf("manual order not honoured: %+v", items)
	}
	if err := s.MoveBetweenAlbums(ctx, root, child, []int64{a}); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.ListMedia(ctx, ListParams{AlbumID: root, Limit: 10}); n != 2 {
		t.Errorf("move should remove from the source album, got %d", n)
	}
	s.DeleteAlbum(ctx, root)
	albums, _ := s.ListAlbums(ctx)
	if len(albums) != 1 || albums[0].ParentID != nil {
		t.Errorf("deleting a parent must re-home its children at the top level: %+v", albums)
	}
}

func TestDuplicateSharesFile(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	a := add(t, s, "a.jpg", "image", 1)
	ids, err := s.Duplicate(ctx, []int64{a})
	if err != nil || len(ids) != 1 || ids[0] == a {
		t.Fatalf("duplicate: %v %v", ids, err)
	}
	orig, _ := s.GetMedia(ctx, a)
	dup, _ := s.GetMedia(ctx, ids[0])
	if orig.SHA256 != dup.SHA256 {
		t.Error("a duplicate must reference the same stored file")
	}
}

package app

import (
	"testing"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/database"
	"github.com/OUBIGFA/FreeFolio/internal/vault"
)

// queuedDBHost runs database reads only when the test says so, as the
// window does: off the main thread, the result applied on a later frame.
type queuedDBHost struct {
	*App
	jobs []func() func()
}

func (h *queuedDBHost) backgroundResult(work func() func()) { h.jobs = append(h.jobs, work) }

func (h *queuedDBHost) runJobs() {
	for len(h.jobs) > 0 {
		job := h.jobs[0]
		h.jobs = h.jobs[1:]
		job()()
	}
}

// A change on disk anywhere in the space rereads the databases the sidebar
// and embedded views show. Until the new read arrives they keep what was read
// before: dropping it made an expanded database's view rows vanish for a
// frame after every autosave, so the rows below moved up and back.
func TestDatabaseCacheKeepsLastReadWhileRereading(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	_, dbRel := seedAppDatabase(t, a, "里程碑")
	h := &queuedDBHost{App: a}
	df := a.databases
	df.host = h

	if df.cachedDatabase(sp, dbRel).store != nil || len(df.databaseCatalogFor(sp)) != 0 {
		t.Fatal("first read finished before the background work ran")
	}
	h.runJobs()
	first := df.cachedDatabase(sp, dbRel)
	if first.pending || first.store == nil || len(df.databaseCatalogFor(sp)) != 1 {
		t.Fatalf("first read not applied: %+v", first)
	}
	state := first.state

	if err := first.store.AddView(database.ViewConfig{ID: "v_board", Name: "看板", Type: database.ViewBoard}, false); err != nil {
		t.Fatal(err)
	}
	text, err := first.store.EncodeMarkdown(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, dbRel, text); err != nil {
		t.Fatal(err)
	}
	stale := first.store
	df.invalidatePageDBCache(sp.ID)

	again := df.cachedDatabase(sp, dbRel)
	if again.pending || again.store != stale || len(sidebarViewsFromDatabase(again.store.SchemaSnapshot())) == 0 {
		t.Fatalf("reread dropped the database shown meanwhile: %+v", again)
	}
	if len(df.databaseCatalogFor(sp)) != 1 {
		t.Fatal("reread dropped the database list shown meanwhile")
	}

	// A further change while the read is under way discards that read.
	df.invalidatePageDBCache(sp.ID)
	h.runJobs()
	if got := df.cachedDatabase(sp, dbRel); got.store != stale {
		t.Fatal("a read overtaken by a later change was applied")
	}
	h.runJobs()
	fresh := df.cachedDatabase(sp, dbRel)
	if v, _ := fresh.store.Database().ViewByID("v_board"); fresh.store == stale || v == nil {
		t.Fatal("reread did not bring the file's new contents")
	}
	if fresh.state != state || fresh.state.Store != fresh.store {
		t.Fatal("reread replaced the view state instead of its store")
	}
	if len(h.jobs) != 0 || df.cachedDatabase(sp, dbRel) != fresh || len(h.jobs) != 0 {
		t.Fatal("an unchanged database was read again")
	}
}

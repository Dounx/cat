package engine_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dounx/cat/core/api"
	"github.com/dounx/cat/core/engine"
	"github.com/dounx/cat/core/event"
	"github.com/dounx/cat/core/store"
)

func TestLabelsStoreSearchAndCascade(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	if err := st.SaveInstance(&store.Instance{ID: "qq-1", Plugin: "qqbot", Name: "QQ", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveLabel(store.IdentityLabel{
		Source: "qq-1",
		Kind:   engine.LabelKindConversation,
		ID:     "user:313ADCE60AD688FBEF1996A97B2BCD7D",
		Name:   "我的 QQ",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveEvent(&event.Event{
		ID:           "e1",
		Source:       "qq-1",
		Plugin:       "qqbot",
		Type:         "message.created",
		Time:         time.Now().UTC(),
		Conversation: &event.Conversation{ID: "user:313ADCE60AD688FBEF1996A97B2BCD7D", Kind: "private"},
		Actor:        &event.Actor{ID: "313ADCE60AD688FBEF1996A97B2BCD7D"},
		Payload:      map[string]any{"text": "hello"},
	}); err != nil {
		t.Fatal(err)
	}

	found, err := st.ListEvents(store.EventFilter{Query: "我的 QQ"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != "e1" {
		t.Fatalf("expected event matched by label, got %+v", found)
	}

	if err := st.DeleteInstance("qq-1"); err != nil {
		t.Fatal(err)
	}
	left, err := st.ListLabels("qq-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("expected labels deleted with instance, got %+v", left)
	}
}

func TestLabelsEngineIndexAndBackup(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	eng := engine.New(st, t.TempDir(), nil)
	ch, cancel := eng.Subscribe()
	defer cancel()

	saved, err := eng.SetLabel("qq-1", "conversation", "user:abc", "  测试小号  ")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "测试小号" {
		t.Fatalf("expected trimmed name, got %q", saved.Name)
	}
	select {
	case msg := <-ch:
		if msg.Kind != "labels" {
			t.Fatalf("expected labels event, got %q", msg.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("expected labels SSE publish")
	}

	if _, err := eng.SetLabel("qq-1", "actor", "u2", "张三"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.SetLabel("qq-1", "invalid", "x", "bad"); err == nil {
		t.Fatal("expected error for invalid kind")
	}
	if _, err := eng.SetLabel("qq-1", "actor", "u3", strings.Repeat("字", 81)); err == nil {
		t.Fatal("expected error for overlong label")
	}

	list, err := eng.ListLabels("")
	if err != nil {
		t.Fatal(err)
	}
	idx := engine.BuildLabelIndex(list)
	if got := idx.Actor("qq-1", "abc", &event.Conversation{ID: "user:abc", Kind: "private"}); got != "测试小号" {
		t.Fatalf("expected private conversation fallback for actor, got %q", got)
	}
	if got := idx.Conversation("qq-1", "user:u2", "private", "u2"); got != "张三" {
		t.Fatalf("expected actor fallback for private conversation, got %q", got)
	}
	if got := idx.Conversation("qq-1", "group:g1", "group", "u2"); got != "" {
		t.Fatalf("group conversation must not inherit actor label, got %q", got)
	}

	bk, err := eng.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	if len(bk.Labels) != 2 {
		t.Fatalf("expected 2 exported labels, got %d", len(bk.Labels))
	}

	if _, err := eng.SetLabel("qq-1", "conversation", "user:abc", ""); err != nil {
		t.Fatal(err)
	}
	afterDel, _ := eng.ListLabels("qq-1")
	if len(afterDel) != 1 {
		t.Fatalf("expected 1 label after empty-name clear, got %d", len(afterDel))
	}

	res, err := eng.ImportBackup(bk, "merge")
	if err != nil {
		t.Fatal(err)
	}
	if res.LabelsImported != 1 {
		t.Fatalf("expected 1 missing label imported in merge mode, got %d", res.LabelsImported)
	}
	restored, _ := eng.ListLabels("qq-1")
	if len(restored) != 2 {
		t.Fatalf("expected 2 labels after merge import, got %d", len(restored))
	}
}

func TestLabelsAPI(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	eng := engine.New(st, t.TempDir(), nil)
	srv := &api.Server{Engine: eng}
	h := srv.Handler()

	body := bytes.NewBufferString(`{"source":"qq-1","kind":"conversation","id":"user:123","name":"运维群"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/labels", body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("PUT /api/labels status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/labels?source=qq-1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET /api/labels status=%d", rec.Code)
	}
	var got []store.IdentityLabel
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "运维群" {
		t.Fatalf("unexpected labels: %+v", got)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/labels?source=qq-1&kind=conversation&id=user:123", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("DELETE /api/labels status=%d body=%s", rec.Code, rec.Body.String())
	}
	left, _ := eng.ListLabels("qq-1")
	if len(left) != 0 {
		t.Fatalf("expected 0 labels after DELETE, got %+v", left)
	}
}

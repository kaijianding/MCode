package app

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"mcode/internal/frontdesk"
	"mcode/internal/nmem"
	"mcode/internal/store"
)

type residentBackend struct {
	frontdeskMemoryBackend
	memories map[string]nmem.Memory
}

func (b residentBackend) get(_ context.Context, _, id string) (nmem.Memory, error) {
	m, ok := b.memories[id]
	if !ok {
		return nmem.Memory{}, errors.New("not found")
	}
	return m, nil
}

func TestFrontdeskMemoryResident(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, p := range []store.MemoryProposal{
		{ID: "p1", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusAccepted, RemoteMemoryID: "m1"},
		{ID: "p2", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusAccepted, RemoteMemoryID: "gone"},
		{ID: "p3", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusAccepted, RemoteMemoryID: "m1"},
		{ID: "p4", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceAgent, Status: store.MemoryProposalStatusAccepted, RemoteMemoryID: "agent"},
		{ID: "p5", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusAccepted, RemoteMemoryID: "m2"},
		{ID: "p6", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusAccepted},
		{ID: "p7", ProjectPath: "/p", Title: "t", Source: store.MemoryProposalSourceUser, Status: store.MemoryProposalStatusPending, RemoteMemoryID: "pending"},
	} {
		if _, err := st.CreateMemoryProposal(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	m := frontdeskMemory{store: st, backend: residentBackend{memories: map[string]nmem.Memory{
		"m1":      {ID: "m1", Content: "当前内容"},
		"m2":      {ID: "m2", Content: "第二条"},
		"agent":   {ID: "agent", Content: "代理写入"},
		"pending": {ID: "pending", Content: "待采纳"},
	}}}
	got, err := m.Resident(ctx, "/p")
	if err != nil {
		t.Fatal(err)
	}
	want := []frontdesk.MemoryHit{{ID: "m2", Content: "第二条"}, {ID: "m1", Content: "当前内容"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("常驻记忆 = %+v，期望 %+v", got, want)
	}
	if _, err := (frontdeskMemory{store: st}).Resident(ctx, "/p"); !errors.Is(err, errFrontdeskMemoryUnavailable) {
		t.Fatalf("后端缺失时错误 = %v", err)
	}
}

package app

import (
	"testing"

	"mcode/internal/remote/wire"
	"mcode/internal/testenv"
)

func TestProviderWireToUICapabilities(t *testing.T) {
	testenv.TempHome(t)
	effort := "medium"
	src := wire.Provider{Models: []wire.ProviderModel{{
		ID: "opus", Efforts: []string{"low", "medium", "high"},
		DefaultEffort: &effort, SupportsFast: true, Secondary: true,
	}}}
	dst := ProviderWireToUI(src)
	model := dst.Models[0]
	if model.DefaultEffort != effort || !model.SupportsFast || len(model.Efforts) != 3 {
		t.Fatalf("capabilities were lost in conversion: %+v", model)
	}
	if !model.Secondary {
		t.Fatalf("secondary 标记在转换中丢失: %+v", model)
	}
	model.Efforts[0] = "changed"
	if src.Models[0].Efforts[0] != "low" {
		t.Fatal("UI model efforts alias the wire model")
	}
}

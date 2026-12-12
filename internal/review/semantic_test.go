package review

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestLocalRanking(t *testing.T) {
	n := Notes{Files: fstest.MapFS{"one.md": &fstest.MapFile{Data: []byte("# Hola\nregla uno\n# Envíos\nprueba dos\n# Otra\nprueba tres")}}}
	hits, err := n.semantic(SearchInput{"Shipping"}, func(texts []string) ([]float64, error) {
		if len(texts) != 4 || !strings.Contains(texts[2], "Envíos") {
			t.Fatalf("bad input %v", texts)
		}
		return []float64{0.15, 0.95, 0.63}, nil
	})
	if err != nil || len(hits.Matches) != 2 || hits.Matches[0].Heading != "Envíos" {
		t.Fatal(hits, err)
	}
	section, err := n.Read(SectionInput{Ref: hits.Matches[0].Ref})
	if err != nil || section.Text != "prueba dos" {
		t.Fatal(section, err)
	}
	t.Setenv("ARTURITO_PYTHON", "")
	if _, err := n.Semantic(SearchInput{"ejemplo"}); err == nil {
		t.Fatal("missing runtime must be explicit")
	}
}

func TestOptionalModel(t *testing.T) {
	if !ModelConfigured() {
		t.Skip("optional encoder not configured")
	}
	n := Notes{Files: fstest.MapFS{"demo.md": &fstest.MapFile{Data: []byte("# Envíos\nModificar la dirección de entrega de un paquete.\n# Cocina\nReceta para preparar sopa de tomate.")}}}
	hits, err := n.Semantic(SearchInput{"Change the delivery address of a parcel"})
	if err != nil || len(hits.Matches) == 0 || hits.Matches[0].Heading != "Envíos" {
		t.Fatal(hits, err)
	}
}

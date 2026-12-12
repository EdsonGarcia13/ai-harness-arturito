package review

import (
	"testing"
	"testing/fstest"
)

func TestLocalRanking(t *testing.T) {
	n := Notes{Files: fstest.MapFS{"one.md": &fstest.MapFile{Data: []byte("# Hola\nregla uno\n# Envíos\nprueba dos\n# Otra\nprueba tres")}}}
	var parts []part
	if err := n.walk(func(p part) { parts = append(parts, p) }); err != nil {
		t.Fatal(err)
	}
	hits, err := evidence("Shipping", parts, [][3]int{{1, 0, len([]rune(parts[1].body))}, {2, 0, len([]rune(parts[2].body))}})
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

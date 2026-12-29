package core

import (
	"go/importer"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// A method the table lacks would raise a state to complete that must not be.
func TestOutsideMethodsHoldWhatGoTypesDeclares(t *testing.T) {
	imp := importer.Default()
	for name, known := range outsideMethods {
		at := strings.LastIndexByte(name, '.')
		pkg, err := imp.Import(name[:at])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		obj := pkg.Scope().Lookup(name[at+1:])
		if obj == nil {
			t.Errorf("%s is not declared", name)
			continue
		}
		typ := obj.Type()
		if !types.IsInterface(typ) {
			typ = types.NewPointer(typ)
		}
		methods := types.NewMethodSet(typ)
		for i := range methods.Len() {
			if f := methods.At(i).Obj(); f.Exported() && !slices.Contains(known, f.Name()) {
				t.Errorf("%s lacks %s", name, f.Name())
			}
		}
	}
}

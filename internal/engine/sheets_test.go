package engine

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestLinkedWorkbook(t *testing.T) {
	ctx := t.Context()
	b := Binding{Sheets: SalesSheets(), Report: filepath.Join(t.TempDir(), "store.xlsx"), Script: "return previous"}
	in := tables{
		"Products":  {{"sku": "A", "name": "Coffee", "opening": 10, "stock": 10, "price": 2.35}, {"sku": "B", "name": "Tea", "opening": 6, "stock": 6, "price": 5}},
		"Customers": {{"id": "C", "name": "Alex", "email": "alex@example.com"}},
		"Orders":    {},
	}
	var err error
	b.Revision, err = b.writeTables(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	update := func(cells map[string]any) {
		t.Helper()
		f, err := excelize.OpenFile(b.Report)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for cell, value := range cells {
			if err = f.SetCellValue("Orders", cell, value); err != nil {
				t.Fatal(err)
			}
		}
		if err = f.Save(); err != nil {
			t.Fatal(err)
		}
	}
	sync := func(a, z, total string) {
		t.Helper()
		result, err := b.Reload(ctx)
		if err != nil || result.Revision == "" {
			t.Fatal(result, err)
		}
		b.Revision = result.Revision
		if next, err := b.Reload(ctx); err != nil || next.Revision != "" {
			t.Fatal("repeated same update", err)
		}
		out, err := b.readTables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if out["Products"][0]["stock"] != a || out["Products"][1]["stock"] != z {
			t.Fatal(out)
		}
		if total != "" && out["Orders"][0]["total"] != total {
			t.Fatal(out)
		}
	}
	update(map[string]any{"A2": "O1", "B2": "A", "C2": "C", "D2": 3, "E2": 2.35})
	sync("7", "6", "7.05")
	update(map[string]any{"D2": 5})
	sync("5", "6", "11.75")
	update(map[string]any{"B2": "B", "E2": 5})
	sync("10", "1", "25")
	update(map[string]any{"D2": 7})
	rev, err := Revision(b.Report)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Reload(ctx); err == nil {
		t.Fatal("oversold")
	}
	if after, err := Revision(b.Report); err != nil || after != rev {
		t.Fatal("invalid change overwrote external file")
	}
	f, err := excelize.OpenFile(b.Report)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.RemoveRow("Orders", 2); err != nil {
		t.Fatal(err)
	}
	if err = f.Save(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	sync("10", "6", "")
	for _, bad := range []string{"return {Products:[],Customers:[]}", "previous.Products.push(previous.Products[0]); return previous", "previous.Orders.push({id:'x',sku:'A',customerId:'missing',quantity:1,unitPrice:2}); return previous"} {
		b.Script = bad
		if _, err := b.Call(ctx, "report.run", true, nil); err == nil {
			t.Fatal("accepted", bad)
		}
		if after, err := Revision(b.Report); err != nil || after != b.Revision {
			t.Fatal("partial write")
		}
	}
}

func TestOtherSheets(t *testing.T) {
	b := Binding{Sheets: map[string][]string{"People": {"id", "name"}, "Places": {"id", "city"}}, Report: filepath.Join(t.TempDir(), "teams.xlsx"), Script: `previous.People.push({id:"01",name:"Alex"});return previous`}
	ctx := t.Context()
	if _, err := b.Call(ctx, "report.preview", false, nil); err != nil {
		t.Fatal(err)
	}
	if hash, err := Revision(b.Report); err != nil || hash != "" {
		t.Fatal("preview wrote the workbook")
	}
	if _, err := b.Call(ctx, "report.run", true, nil); err != nil {
		t.Fatal(err)
	}
	r, err := b.Call(ctx, "report.list", false, Row{"sheet": "People"})
	if err != nil || r.Data["rows"].([]any)[0].(Row)["id"] != "01" {
		t.Fatal(r, err)
	}
	if _, err = b.Call(ctx, "report.list", false, Row{"sheet": "Unknown"}); err == nil {
		t.Fatal("accepted unknown sheet")
	}
}

func TestSalesScriptMustHandleNewKeys(t *testing.T) {
	b := Binding{Sheets: SalesSheets(), Script: "return previous"}
	if err := b.CheckSheetScript(t.Context()); err == nil {
		t.Fatal("accepted a script that ignores new keys")
	}
}

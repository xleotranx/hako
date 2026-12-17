package apps

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/hako/internal/engine"
	"github.com/xuri/excelize/v2"
)

const inventoryPrompt = `Build an inventory management app with Excel as its database. Start empty. Use one worksheet with columns sku, name, quantity, price. Show a searchable product table, product count, total stock value and low stock count (quantity below 5). Put a compact form above the table with text inputs SKU, Name, Quantity and Price and a Save button. Edit on each row loads the form. Save adds or updates by unique SKU. Delete on each row asks for confirmation. Reject negative prices and invalid or negative quantities. If I change the Excel workbook directly, refresh the app automatically. Keep all my other products when I save.`

func TestLiveInventory(t *testing.T) {
	parent := os.Getenv("HAKO_LIVE_INVENTORY")
	if parent == "" {
		t.Skip("set HAKO_LIVE_INVENTORY to a temporary output directory")
	}
	dir, err := os.MkdirTemp(parent, "run-")
	if err != nil {
		t.Fatal(err)
	}
	r, wait := liveRig(t, dir)
	r.draft = inventoryPrompt
	r.press("Build app")
	wait(2*time.Minute, func() bool { return !r.open.busy() })
	a := r.open
	if a.Workflow == nil || a.err != "" {
		t.Fatal("inventory generation failed:", strings.ReplaceAll(a.err, r.key, "[redacted]"))
	}
	verifyInventory(t, r, wait)
}

func verifyInventory(t *testing.T, r *rig, wait func(time.Duration, func() bool)) {
	a := r.open
	r.tt.SetSize(1200, 980)
	settle := func() {
		wait(10*time.Second, func() bool { return a.exec.active == 0 })
		r.tt.Frame()
		r.tt.Advance(time.Second)
		r.tt.Frame()
	}
	settle()
	if a.Workflow.Trigger != "Excel" {
		t.Fatal("no Excel sync", a.Workflow.Trigger)
	}
	path := r.binding(a, a.Workflow).Report
	click, enter := r.control, r.enter
	save := func() {
		t.Helper()
		click("Save")
		settle()
	}
	add := func(sku, name, qty, price string) {
		t.Helper()
		enter("SKU", sku)
		enter("Name", name)
		enter("Quantity", qty)
		enter("Price", price)
		save()
	}
	check := func(total string, want ...string) {
		t.Helper()
		rows, err := engine.Workbook(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, row := range rows {
			got[fmt.Sprint(row["sku"], "/", row["name"], "/", row["quantity"], "/", row["price"])] = true
		}
		shoot(t, r.tt, "stock")
		t.Log(total, rows)
		if len(want) != len(rows) || !r.tt.HasText(total) {
			t.Fatal(r.tt.Texts(), a.Workflow.History, a.run.Problems())
		}
		for _, v := range want {
			if !got[v] {
				t.Fatal("missing product", v)
			}
		}
	}
	add("A1", "Coffee", "3", "12.5")
	check("$37.50", "A1/Coffee/3/12.5")
	add("B2", "Tea", "8", "2")
	check("$53.50", "A1/Coffee/3/12.5", "B2/Tea/8/2")
	enter("Search", "Coffee")
	if r.tt.HasText("Tea") || !r.tt.HasText("Coffee") {
		t.Fatal("search failed", r.tt.Texts())
	}
	click("Search")
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Key(0, ui.KeyBackspace)
	settle()
	if !r.tt.HasText("Tea") {
		t.Fatal("clear search failed", r.tt.Texts())
	}
	click("Edit")
	enter("Name", "Beans")
	enter("Quantity", "6")
	save()
	check("$91.00", "A1/Beans/6/12.5", "B2/Tea/8/2")
	// Simulate a second editor writing to the actual Excel file.
	old := a.Workflow.Revision
	book, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sheet := book.GetSheetName(0)
	for cell, value := range map[string]any{"C2": 9, "A4": "C3", "B4": "Cocoa", "C4": 2, "D4": 4.25} {
		if err = book.SetCellValue(sheet, cell, value); err != nil {
			t.Fatal(err)
		}
	}
	if err = book.Save(); err != nil {
		t.Fatal(err)
	}
	if err = book.Close(); err != nil {
		t.Fatal(err)
	}
	wait(10*time.Second, func() bool { return a.Workflow.Revision != old })
	settle()
	check("$137.00", "A1/Beans/9/12.5", "B2/Tea/8/2", "C3/Cocoa/2/4.25")
	click("Delete")
	settle()
	r.press("Cancel")
	settle()
	check("$137.00", "A1/Beans/9/12.5", "B2/Tea/8/2", "C3/Cocoa/2/4.25")
	click("Delete")
	settle()
	r.press("Delete")
	settle()
	check("$24.50", "B2/Tea/8/2", "C3/Cocoa/2/4.25")
	add("B2", "Tea", "10", "2")
	check("$28.50", "B2/Tea/10/2", "C3/Cocoa/2/4.25")
	for _, bad := range [][2]string{{"-1", "2"}, {"2.4", "2"}, {"abc", "2"}, {"3", "-1"}} {
		add("X", "Bad row", bad[0], bad[1])
		check("$28.50", "B2/Tea/10/2", "C3/Cocoa/2/4.25")
	}
	add("D4", "Milk", "2", "3.25")
	check("$35.00", "B2/Tea/10/2", "C3/Cocoa/2/4.25", "D4/Milk/2/3.25")
}

func (r *rig) control(name string) {
	r.t.Helper()
	r.tt.Frame()
	for _, x := range r.tt.AccessAll() {
		if x.Name == name && x.Role != ui.RoleText && x.Role != ui.RoleGroup && x.Role != ui.RoleColumnHeader {
			r.tt.ClickAt(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
			r.tt.Frame()
			return
		}
	}
	r.t.Fatal("no control", name, r.tt.Texts())
}
func (r *rig) enter(name, text string) {
	r.t.Helper()
	r.control(name)
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Type(text)
	r.tt.Frame()
}

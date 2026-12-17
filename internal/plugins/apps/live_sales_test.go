package apps

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xleotranx/hako/internal/engine"
	"github.com/xuri/excelize/v2"
)

const salesPrompt = `Build a sales and inventory app with one Excel database and three sheets Products, Customers, Orders. Start empty. Show summary metrics for revenue and units in stock, then tabs named Products, Customers and Orders. Each tab has a compact form above its table. Products text fields: SKU, Product name, Opening stock, Price; button Save product. Customers text fields: Customer ID, Customer name, Email; button Save customer. Orders text fields: Order ID, Order SKU, Buyer ID, Quantity; button Save order. Use those exact English labels. Show the available stock for each product and total for each order. Edit and Delete buttons on each row, confirm deletions. Save by unique ID. Each order is for one product and customer. Deduct stock when adding an order, adjust when editing quantity or switching products, restore on delete. Reject overselling and unknown products or customers. Preserve sale prices when the product price changes.`

func TestLiveSales(t *testing.T) {
	parent := os.Getenv("HAKO_LIVE_SALES")
	if parent == "" {
		t.Skip("set HAKO_LIVE_SALES to a temporary output directory")
	}
	dir, err := os.MkdirTemp(parent, "run-")
	if err != nil {
		t.Fatal(err)
	}
	r, wait := liveRig(t, dir)
	r.draft = salesPrompt
	r.press("Build app")
	wait(2*time.Minute, func() bool { return !r.open.busy() })
	a := r.open
	if a.Workflow == nil || a.err != "" {
		t.Fatal("sales generation failed:", strings.ReplaceAll(a.err, r.key, "[redacted]"))
	}
	verifySales(t, r, wait)
}

func verifySales(t *testing.T, r *rig, wait func(time.Duration, func() bool)) {
	a := r.open
	r.tt.SetSize(1240, 960)
	settle := func() {
		wait(12*time.Second, func() bool { return a.exec.active == 0 })
		r.tt.Frame()
		r.tt.Advance(time.Second)
		r.tt.Frame()
	}
	settle()
	if !reflect.DeepEqual(a.Workflow.Sheets, engine.SalesSheets()) {
		t.Fatal(a.Workflow.Sheets)
	}
	path := r.binding(a, a.Workflow).Report
	submit := func(button string, fields ...string) {
		t.Helper()
		for i := 0; i < len(fields); i += 2 {
			r.enter(fields[i], fields[i+1])
		}
		r.control(button)
		settle()
	}
	check := func(stockA, stockB int, want ...string) {
		t.Helper()
		f, err := excelize.OpenFile(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		data := map[string][][]string{}
		for name, headers := range engine.SalesSheets() {
			rows, err := f.GetRows(name)
			if err != nil || len(rows) == 0 || !reflect.DeepEqual(rows[0], headers) {
				t.Fatal(name, rows, err)
			}
			data[name] = rows[1:]
		}
		got := []string{}
		for _, o := range data["Orders"] {
			got = append(got, strings.Join(o, "/"))
		}
		t.Log(data)
		shoot(t, r.tt, "sales")
		if len(data["Products"]) != 2 || len(data["Customers"]) != 2 || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatal("unexpected records", a.Workflow.History, a.run.Problems(), r.tt.Texts())
		}
		stocks := map[string]string{}
		for _, p := range data["Products"] {
			stocks[p[0]] = p[4]
		}
		if stocks["P1"] != fmt.Sprint(stockA) || stocks["P2"] != fmt.Sprint(stockB) {
			t.Fatal(stocks, a.Workflow.History)
		}
	}
	product := func(id, name, opening, price string) {
		submit("Save product", "SKU", id, "Product name", name, "Opening stock", opening, "Price", price)
	}
	customer := func(id, name string) {
		submit("Save customer", "Customer ID", id, "Customer name", name, "Email", id+"@example.com")
	}
	order := func(id, sku, customer, qty string) {
		submit("Save order", "Order ID", id, "Order SKU", sku, "Buyer ID", customer, "Quantity", qty)
	}
	r.control("Products")
	product("P1", "Coffee", "20", "12.5")
	product("P2", "Tea", "12", "4.25")
	r.control("Customers")
	customer("C1", "Alex")
	customer("C2", "Sam")
	r.control("Orders")
	check(20, 12)
	order("O1", "P1", "C1", "3")
	check(17, 12, "O1/P1/C1/3/12.5/37.5")
	r.control("Edit")
	submit("Save order", "Quantity", "7")
	check(13, 12, "O1/P1/C1/7/12.5/87.5")
	r.control("Edit")
	submit("Save order", "Order SKU", "P2", "Buyer ID", "C2", "Quantity", "4")
	check(20, 8, "O1/P2/C2/4/4.25/17")
	rev := a.Workflow.Revision
	for _, bad := range [][3]string{{"P2", "C1", "9"}, {"BAD", "C1", "1"}, {"P1", "BAD", "1"}, {"P1", "C1", "-1"}, {"P1", "C1", "1.5"}} {
		order("O2", bad[0], bad[1], bad[2])
		hash, err := engine.Revision(path)
		if err != nil || hash != rev {
			t.Fatal("invalid order changed workbook", bad, err)
		}
	}
	r.control("Delete")
	settle()
	r.press("Cancel")
	settle()
	check(20, 8, "O1/P2/C2/4/4.25/17")
	r.control("Delete")
	settle()
	r.press("Delete")
	settle()
	check(20, 12)
	order("O3", "P1", "C1", "4")
	order("O4", "P1", "C2", "2")
	order("O5", "P2", "C1", "3")
	check(14, 9, "O3/P1/C1/4/12.5/50", "O4/P1/C2/2/12.5/25", "O5/P2/C1/3/4.25/12.75")
	r.control("Products")
	product("P1", "Coffee", "20", "16")
	check(14, 9, "O3/P1/C1/4/12.5/50", "O4/P1/C2/2/12.5/25", "O5/P2/C1/3/4.25/12.75")
}

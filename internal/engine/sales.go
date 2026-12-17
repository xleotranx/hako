package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// SalesSheets defines the linked stock ledger. Its derived fields are maintained
// by the same code for generated actions and external workbook edits.
func SalesSheets() map[string][]string {
	return map[string][]string{
		"Products":  {"sku", "name", "opening", "price", "stock"},
		"Customers": {"id", "name", "email"},
		"Orders":    {"id", "sku", "customerId", "quantity", "unitPrice", "total"},
	}
}

func (b Binding) isSales() bool { return reflect.DeepEqual(b.Sheets, SalesSheets()) }

func number(v any, scale float64) (int64, error) {
	n, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(v)), 64)
	scaled := n * scale
	if err != nil || math.IsNaN(scaled) || scaled < 0 || scaled > 1e12 || (scale == 1 && scaled != math.Trunc(scaled)) || math.Abs(scaled-math.Round(scaled)) > 0.0001 {
		return 0, errors.New("expected a non-negative number with the correct precision")
	}
	return int64(math.Round(scaled)), nil
}

// Rebuild balances from opening quantities, so retries and order edits never
// apply the same sale twice. Monetary arithmetic uses cents.
func reconcileSales(data tables) (bool, error) {
	available := map[string]int64{}
	customers := map[string]bool{}
	changed := false
	for _, row := range data["Products"] {
		if row == nil {
			return false, errors.New("invalid product")
		}
		sku := fmt.Sprint(row["sku"])
		opening, err := number(row["opening"], 1)
		if err != nil {
			return false, fmt.Errorf("invalid opening stock for %s", sku)
		}
		price, err := number(row["price"], 100)
		if err != nil {
			return false, fmt.Errorf("invalid price for %s", sku)
		}
		row["opening"], row["price"] = opening, float64(price)/100
		available[sku] = opening
	}
	for _, row := range data["Customers"] {
		customers[fmt.Sprint(row["id"])] = true
	}
	for _, row := range data["Orders"] {
		id, sku := fmt.Sprint(row["id"]), fmt.Sprint(row["sku"])
		if _, ok := available[sku]; !ok {
			return false, fmt.Errorf("order %s needs an existing product", id)
		}
		if !customers[fmt.Sprint(row["customerId"])] {
			return false, fmt.Errorf("order %s needs an existing customer", id)
		}
		qty, err := number(row["quantity"], 1)
		if err != nil || qty == 0 {
			return false, errors.New("order quantity must be a positive whole number")
		}
		if qty > available[sku] {
			return false, fmt.Errorf("not enough stock for %s", sku)
		}
		cents, err := number(row["unitPrice"], 100)
		if err != nil || cents > 1_000_000_000_000/qty {
			return false, fmt.Errorf("invalid price or total for order %s", id)
		}
		available[sku] -= qty
		total := float64(cents*qty) / 100
		changed = changed || fmt.Sprint(row["total"]) != fmt.Sprint(total)
		row["quantity"], row["unitPrice"], row["total"] = qty, float64(cents)/100, total
	}
	for _, row := range data["Products"] {
		stock := available[fmt.Sprint(row["sku"])]
		changed = changed || fmt.Sprint(row["stock"]) != fmt.Sprint(stock)
		row["stock"] = stock
	}
	return changed, nil
}

// Check the generated script on synthetic records before installing it. Pass
// strings between actions just as the Excel reader does.
func (b Binding) checkSalesActions(ctx context.Context) error {
	data := b.emptyTables()
	for _, step := range []struct {
		args          Row
		stock, orders int
	}{
		{Row{"action": "saveProduct", "sku": "P1", "name": "Tea", "opening": "10", "price": "2.50"}, 10, 0},
		{Row{"action": "saveCustomer", "id": "C1", "name": "Alex", "email": "alex@example.com"}, 10, 0},
		{Row{"action": "saveOrder", "id": "O1", "customerId": "C1", "sku": "P1", "quantity": "2"}, 8, 1},
		{Row{"action": "saveOrder", "id": "O1", "customerId": "C1", "sku": "P1", "quantity": "5"}, 5, 1},
		{Row{"action": "deleteOrder", "id": "O1"}, 10, 0},
	} {
		out, err := b.transformSheets(ctx, data, step.args)
		if err != nil {
			return fmt.Errorf("testing %s: %w", step.args["action"], err)
		}
		if len(out["Products"]) != 1 || fmt.Sprint(out["Products"][0]["stock"]) != fmt.Sprint(step.stock) || len(out["Orders"]) != step.orders {
			return fmt.Errorf("test of %s failed: save must insert new keys or replace existing keys and preserve other records", step.args["action"])
		}
		for _, rows := range out {
			for _, row := range rows {
				for k, v := range row {
					row[k] = fmt.Sprint(v)
				}
			}
		}
		data = out
	}
	return nil
}

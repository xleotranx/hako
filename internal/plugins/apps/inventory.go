package apps

// This template uses the previous report as its table. Only an explicit action
// edits a record. An unattended refresh can never repeat the last form action.
func (p *Plugin) newInventory() {
	p.template("Inventory", "Manage an Excel inventory. The saved script takes {action,sku,name,quantity} with action save or remove. Import uses action import.", inventoryView, inventoryScript)
}

const inventoryView = `root = App("Inventory", [summary, form, actions, table], "Enter an existing SKU to update it. Import a connected sheet with sku, name and quantity columns.")
$sku = ""
$name = ""
$qty = 0
items = Query("report.list", {}, {rows: []})
save = Mutation("report.run", {action: "save", sku: $sku, name: $name, quantity: $qty})
remove = Mutation("report.run", {action: "remove", sku: $sku})
load = Mutation("report.run", {action: "import"})
summary = Metric("Products", @Count(items.rows))
form = Form([Row([Input("SKU", $sku, "A001", "text", {required: true}), Input("Product", $name, "Coffee", "text", {required: true}), NumberInput("Quantity", $qty, 0, 1000000, 1)])], "Save product", @Action([@Run(save), @Reset($sku, $name, $qty)]))
actions = Row([Button("Remove selected SKU", @Action([@Run(remove), @Reset($sku, $name, $qty)]), "ghost", "Remove the product with this SKU?"), Button("Import sheet", @Run(load), "secondary", "Merge the connected sheet and update matching SKUs?")])
table = Table([Col("SKU", items.rows.sku), Col("Product", items.rows.name), Col("Quantity", items.rows.quantity), Col("", @Each(items.rows, "i", Button("Edit", @Action([@Set($sku, i.sku), @Set($name, i.name), @Set($qty, i.quantity * 1)]), "ghost")))], "Add a product or import a sheet.")`

const inventoryScript = `const products = new Map()
function put(row) {
  const sku = String(row.sku ?? "").trim()
  const name = String(row.name ?? "").trim()
  const quantity = Number(row.quantity)
  if (!sku || !name || !Number.isSafeInteger(quantity) ||
      quantity < 0 || quantity > 1000000 || row.quantity === "")
    throw Error("Enter a SKU, product name and whole quantity from 0 to 1000000.")
  products.set(sku, {sku, name, quantity})
}
previous.forEach(put)
if (args.action === "save") put(args)
if (args.action === "remove" && !products.delete(args.sku.trim()))
  throw Error("Select a product with Edit first.")
if (args.action === "import") {
  if (!rows.length) throw Error("Connect an Excel sheet with sku, name and quantity columns.")
  rows.forEach(put)
}
return Array.from(products.values())`

// Package catalogtools is the wire contract of core-platform's read-only catalog tools API (DDD plan phase 4): the
// product, stock and order facts the bot runtime may show a customer. It is deliberately smaller than core's models:
// no costs, customer data, addresses, notes or staff, so the bot service cannot read what the contract does not carry.
package catalogtools

// Variant is one sellable variant of a product.
type Variant struct {
	ID   string `json:"id"`
	SKU  string `json:"sku"`
	Name string `json:"name"`
	// Price is a decimal string, never a float; it is meaningful only when PriceProvided.
	Price         string `json:"price"`
	PriceProvided bool   `json:"price_provided"`
}

// Product is an active product with its variants.
type Product struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Variants    []Variant `json:"variants"`
}

// ProductsPage is one page of the tenant's products, newest first, with the tenant's total.
type ProductsPage struct {
	Products []Product `json:"products"`
	Total    int64     `json:"total"`
}

// Stock maps a variant ID to its available quantity; a variant without an inventory row is absent.
type Stock struct {
	Stock map[string]int `json:"stock"`
}

// VariantLookup answers a lookup by SKU; Found is false when no active product has the SKU.
type VariantLookup struct {
	Found   bool    `json:"found"`
	Variant Variant `json:"variant"`
	// ProductID and ProductName name the owning product, cited by the bot.
	ProductID   string `json:"product_id"`
	ProductName string `json:"product_name"`
}

// Order is the status view of an order: status, payment and totals only.
type Order struct {
	ID            string `json:"id"`
	OrderNumber   string `json:"order_number"`
	Status        string `json:"status"`
	PaymentStatus string `json:"payment_status"`
	Total         string `json:"total"`
	CreatedDate   string `json:"created_date"`
}

// Orders lists the newest orders of one conversation thread.
type Orders struct {
	Orders []Order `json:"orders"`
}

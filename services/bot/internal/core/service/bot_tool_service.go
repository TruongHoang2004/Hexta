package service

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/bot/internal/core/types"
	"golang.org/x/text/unicode/norm"
)

// Bot tool names. Owner rule 2026-12-04: the AI never chooses which tenant or which customer it reads; Go takes both
// from the run (the bot decision's tenant and conversation thread), and customer personal data (name, phone, email,
// address) never goes to the AI.
const (
	BotToolSearchProducts = types.BotToolSearchProducts
	BotToolGetStock       = types.BotToolGetStock
	BotToolOrderStatus    = types.BotToolOrderStatus
)

// Bounds of a tool call: arguments, catalog scan, records and text sizes.
const (
	botToolMaxArgs       = 2048
	botToolMaxQuery      = 200
	botToolScanProducts  = 500
	botToolMaxProducts   = 5
	botToolMaxVariants   = 8
	botToolMaxTextRunes  = 400
	botToolMaxIdentifier = 64
	botToolScanOrders    = 20
	botToolMaxOrders     = 3
)

// BotToolRecord is one citable result, shaped like a knowledge record.
type BotToolRecord struct {
	ID, Title, Text string
	Attributes      map[string]string
}

// BotToolResult is a bounded tool result; Truncated reports that more matches existed.
type BotToolResult struct {
	Records   []BotToolRecord
	Truncated bool
}

// BotToolDecisions reads the bot decision that owns an AI run.
type BotToolDecisions interface {
	BotDecision(ctx context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error)
}

// BotToolCatalog is the read-only tenant data the tools expose, served by core-platform's catalog tools API.
type BotToolCatalog interface {
	TenantActive(ctx context.Context, tenant string) (bool, error)
	Products(ctx context.Context, tenant string, limit, offset int) (catalogtools.ProductsPage, error)
	VariantStock(ctx context.Context, tenant string, variantIDs []string) (map[string]int, error)
	VariantBySKU(ctx context.Context, tenant, sku string) (catalogtools.VariantLookup, error)
	ThreadOrders(ctx context.Context, tenant, thread string, limit int) ([]catalogtools.Order, error)
}

// BotToolPolicies reads what a bot's published playbook says about the live tools; nil means no published playbook.
type BotToolPolicies interface {
	ToolPolicy(ctx context.Context, tenant, botAgent string) (*types.ToolPolicy, *apperrors.Error)
}

// BotToolService runs the bot answer model's live read-only tools. Go authorizes every call: the run must be a
// waiting act-mode bot decision of an active tenant. Arguments are model-written and untrusted; results never carry
// customer contacts, cost prices or internal identifiers beyond the record id.
type BotToolService struct {
	decisions BotToolDecisions
	catalog   BotToolCatalog
	// policies is optional: when set, a tool the decision's bot playbook turns off is refused. Python also stops
	// offering it, so this is the authoritative check.
	policies BotToolPolicies
}

// UsePlaybooks makes the service refuse tools the bot's published playbook turns off.
func (s *BotToolService) UsePlaybooks(source BotToolPolicies) { s.policies = source }

func NewBotToolService(decisions BotToolDecisions, catalog BotToolCatalog) *BotToolService {
	return &BotToolService{decisions: decisions, catalog: catalog}
}

// catalogDown is the answer when core-platform cannot be reached: the tool fails, it never reports an empty catalog.
func catalogDown(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "catalog unavailable")
}

// Execute authorizes the run and runs one tool. Bad arguments are a bad request; an unknown run or a run that is no
// longer waiting is forbidden.
func (s *BotToolService) Execute(ctx context.Context, tenant, runID, tool, arguments string) (*BotToolResult, *apperrors.Error) {
	if len(arguments) > botToolMaxArgs {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("tool arguments too large")
	}
	decision, err := s.decisions.BotDecision(ctx, tenant, runID)
	if err != nil {
		return nil, err
	}
	if decision == nil || decision.Mode != types.BotDecisionAct || decision.Status != types.BotDecisionWaiting {
		return nil, apperrors.ErrForbidden(ctx).SetDetail("run is not an active bot decision")
	}
	active, catalogErr := s.catalog.TenantActive(ctx, tenant)
	if catalogErr != nil {
		return nil, catalogDown(ctx)
	}
	if !active {
		return nil, apperrors.ErrForbidden(ctx).SetDetail("workspace is not active")
	}
	// scope is the bot's knowledge tag keys: product search returns only products whose category is one of them, or
	// that have no category. Empty: the whole catalog.
	scope := []string{}
	if s.policies != nil && decision.BotAgentID != "" {
		policy, err := s.policies.ToolPolicy(ctx, tenant, decision.BotAgentID)
		if err != nil {
			return nil, err
		}
		if policy.ToolDisabled(tool) {
			return nil, apperrors.ErrForbidden(ctx).SetDetail("this tool is turned off for the bot")
		}
		scope = policy.KnowledgeTagKeys()
	}
	switch tool {
	case BotToolSearchProducts:
		var args struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if !decodeToolArgs(arguments, &args) || !validToolText(args.Query, botToolMaxQuery) {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid search_products arguments")
		}
		return s.searchProducts(ctx, tenant, args.Query, args.Limit, scope)
	case BotToolGetStock:
		var args struct {
			SKU string `json:"sku"`
		}
		if !decodeToolArgs(arguments, &args) || !validToolText(args.SKU, botToolMaxIdentifier) {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid get_stock arguments")
		}
		return s.stock(ctx, tenant, strings.TrimSpace(args.SKU))
	case BotToolOrderStatus:
		// The optional order number only filters this conversation's own orders; it never widens the scope.
		var args struct {
			OrderNumber string `json:"order_number"`
		}
		if !decodeToolArgs(arguments, &args) || (args.OrderNumber != "" && !validToolText(args.OrderNumber, botToolMaxIdentifier)) {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid get_order_status arguments")
		}
		return s.conversationOrders(ctx, decision, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(args.OrderNumber), "#")))
	default:
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("unknown tool")
	}
}

func decodeToolArgs(arguments string, target any) bool {
	decoder := json.NewDecoder(bytes.NewReader([]byte(arguments)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && !decoder.More()
}

func validToolText(value string, limit int) bool {
	value = strings.TrimSpace(value)
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

func (s *BotToolService) searchProducts(ctx context.Context, tenant, query string, limit int, scope []string) (*BotToolResult, *apperrors.Error) {
	if limit < 1 || limit > botToolMaxProducts {
		limit = botToolMaxProducts
	}
	terms := []string{}
	for _, term := range strings.Fields(foldSearch(query)) {
		// Single letters match almost every product.
		if utf8.RuneCountInString(term) > 1 {
			terms = append(terms, term)
		}
	}
	if len(terms) == 0 {
		return &BotToolResult{}, nil
	}
	page, err := s.catalog.Products(ctx, tenant, botToolScanProducts, 0)
	if err != nil {
		return nil, catalogDown(ctx)
	}
	products := page.Products
	type scored struct {
		product catalogtools.Product
		score   int
	}
	matches := []scored{}
	for _, product := range products {
		if category := types.KnowledgeTagKey(product.Category); len(scope) > 0 && category != "" && !slices.Contains(scope, category) {
			continue
		}
		names := []string{product.Name, product.Category}
		for _, variant := range product.Variants {
			names = append(names, variant.Name, variant.SKU)
		}
		words := strings.Fields(foldSearch(strings.Join(names, " ")))
		score := 0
		for _, term := range terms {
			if matchesWord(words, term) {
				score++
			}
		}
		if score > 0 {
			matches = append(matches, scored{product, score})
		}
	}
	// Most matched terms first; core's order (newest first) breaks ties.
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	result := &BotToolResult{Truncated: len(matches) > limit || page.Total > int64(len(products))}
	if len(matches) > limit {
		matches = matches[:limit]
	}
	variantIDs := []string{}
	for _, match := range matches {
		for i, variant := range match.product.Variants {
			if i < botToolMaxVariants {
				variantIDs = append(variantIDs, variant.ID)
			}
		}
	}
	stock, err := s.catalog.VariantStock(ctx, tenant, variantIDs)
	if err != nil {
		return nil, catalogDown(ctx)
	}
	for _, match := range matches {
		result.Records = append(result.Records, productRecord(match.product, stock, result))
	}
	return result, nil
}

// productRecord lists a product's variants as attributes (sku, variant, price only when provided, available stock),
// numbered from 1 when the product has several; the shape of synced product knowledge.
func productRecord(product catalogtools.Product, stock map[string]int, result *BotToolResult) BotToolRecord {
	attributes := map[string]string{}
	variants := product.Variants
	if len(variants) > botToolMaxVariants {
		variants, result.Truncated = variants[:botToolMaxVariants], true
	}
	for i, variant := range variants {
		suffix := ""
		if len(variants) > 1 {
			suffix = "_" + strconv.Itoa(i+1)
		}
		attributes["sku"+suffix] = variant.SKU
		attributes["variant"+suffix] = variant.Name
		if variant.PriceProvided {
			attributes["price"+suffix] = variant.Price
		}
		if qty, ok := stock[variant.ID]; ok {
			attributes["stock"+suffix] = strconv.Itoa(qty)
		}
	}
	lines := []string{}
	if product.Category != "" {
		lines = append(lines, "Danh mục: "+product.Category)
	}
	if product.Description != "" {
		lines = append(lines, "Mô tả: "+product.Description)
	}
	return BotToolRecord{ID: "tool:product:" + product.ID, Title: product.Name,
		Text: truncateRunes(strings.Join(lines, "\n"), botToolMaxTextRunes), Attributes: attributes}
}

func (s *BotToolService) stock(ctx context.Context, tenant, sku string) (*BotToolResult, *apperrors.Error) {
	lookup, err := s.catalog.VariantBySKU(ctx, tenant, sku)
	if err != nil {
		return nil, catalogDown(ctx)
	}
	if !lookup.Found {
		return &BotToolResult{}, nil
	}
	variant := lookup.Variant
	stock, err := s.catalog.VariantStock(ctx, tenant, []string{variant.ID})
	if err != nil {
		return nil, catalogDown(ctx)
	}
	attributes := map[string]string{"sku": variant.SKU, "variant": variant.Name}
	if qty, ok := stock[variant.ID]; ok {
		attributes["stock"] = strconv.Itoa(qty)
	}
	if variant.PriceProvided {
		attributes["price"] = variant.Price
	}
	// Cited as the product (the reviewer sees its name); the SKU attribute names the variant.
	return &BotToolResult{Records: []BotToolRecord{{ID: "tool:product:" + lookup.ProductID, Title: lookup.ProductName,
		Text: "Tồn kho còn bán được của biến thể " + variant.Name, Attributes: attributes}}}, nil
}

// conversationOrders lists the orders created from this run's conversation thread (newest first, at most 3), or the
// one with the given number among them. Status, payment and totals only: no customer, address, notes or staff.
func (s *BotToolService) conversationOrders(ctx context.Context, decision *types.BotDecision, number string) (*BotToolResult, *apperrors.Error) {
	if decision.ThreadID == "" {
		return &BotToolResult{}, nil
	}
	orders, err := s.catalog.ThreadOrders(ctx, decision.TenantID, decision.ThreadID, botToolScanOrders)
	if err != nil {
		return nil, catalogDown(ctx)
	}
	result := &BotToolResult{}
	for _, order := range orders {
		if number != "" && !strings.EqualFold(order.OrderNumber, number) {
			continue
		}
		if len(result.Records) == botToolMaxOrders {
			result.Truncated = true
			break
		}
		result.Records = append(result.Records, BotToolRecord{ID: "tool:order:" + order.ID, Title: "Đơn hàng " + order.OrderNumber,
			Text: "Đơn hàng của khách trong cuộc hội thoại này",
			Attributes: map[string]string{"order_number": order.OrderNumber, "status": order.Status,
				"payment_status": order.PaymentStatus, "total": order.Total, "created_date": order.CreatedDate}})
	}
	return result, nil
}

// foldSearch lowercases and strips Vietnamese diacritics (đ → d), keeping letters and digits as space-separated words.
func foldSearch(value string) string {
	var out strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(value)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r == 'đ':
			out.WriteRune('d')
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			out.WriteRune(r)
		default:
			out.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

// matchesWord reports whether a term is one of the words, or the start of one when the term has 4 or more letters
// ("sneak" finds "sneaker", but "thu" does not find "thun").
func matchesWord(words []string, term string) bool {
	for _, word := range words {
		if word == term || (utf8.RuneCountInString(term) >= 4 && strings.HasPrefix(word, term)) {
			return true
		}
	}
	return false
}

func truncateRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit]) + "…"
}

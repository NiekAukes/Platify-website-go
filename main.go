package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// ─── Config ─────────────────────────────────────────────────────────────────

func apiBase() string {
	if v := os.Getenv("API_BASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://platify.eu"
}

func listenAddr() string {
	if v := os.Getenv("PORT"); v != "" {
		return ":" + v
	}
	return ":8080"
}

// ─── Data models ─────────────────────────────────────────────────────────────

type ContentJSON struct {
	Recipe Recipe `json:"recipe"`
}

type RecipeResponse struct {
	ID          string      `json:"id"`
	OwnerID     string      `json:"owner_id"`
	Title       string      `json:"title"`
	ContentJSON ContentJSON `json:"content_json"`
	IsShared    bool        `json:"is_shared"`
	ImageCount  int         `json:"imagecount"`
}

type Recipe struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Image       string    `json:"image"`
	Boards      []string  `json:"boards"`
	Tags        []Tag     `json:"tags"`
	Sections    []Section `json:"sections"`
	Portions    float64   `json:"portions"`
	Grams       float64   `json:"grams"`      // weight of the prepared dish
	ActiveTime  float64   `json:"activeTime"` // minutes
	TotalTime   float64   `json:"totalTime"`  // minutes

	Link *RecipeLink `json:"-"` // only for a recipe read from a link
}

type RecipeLink struct {
	URL    string
	AppURL template.URL
}

type Tag struct {
	Name       string `json:"name"`
	LightColor string `json:"lightColor"`
	DarkColor  string `json:"darkColor"`
}

type Section struct {
	Title       string          `json:"title"`
	Ingredients []Ingredient    `json:"ingredients"`
	Items       []NutritionItem `json:"items"`
	Directions  []Direction     `json:"directions"`
	VideoLink   string          `json:"videoLink"`
	List        []ShoppingItem  `json:"list"`
}

type Ingredient struct {
	Name     string `json:"name"`
	Quantity string `json:"quantity"`
	Unit     string `json:"unit"`

	// Missing in recipes shared by older app versions.
	GramsPerUnit float64    `json:"grams_per_unit"`
	Nutrients    *Nutrients `json:"nutrientsTotal"` // for the whole quantity
	Code         string     `json:"code"`           // barcode or "common-<id>"
}

// ProductPath returns the product page of the ingredient, or "" if it has none.
func (i Ingredient) ProductPath() string {
	id := strings.TrimPrefix(i.Code, "common-")
	if commonID.MatchString(id) && id != i.Code || barcode.MatchString(i.Code) {
		return "/products/" + id
	}
	return ""
}

// ThumbnailURL returns the photo of the ingredient's product, or "" if it has no
// public product. Image links in the recipe JSON are ignored: the uploader sets them.
func (i Ingredient) ThumbnailURL() string {
	if i.ProductPath() == "" {
		return ""
	}
	// The browser needs the public host, not API_BASE_URL.
	return "https://platify.eu/api/v1/thumbnail/" + i.Code
}

type Direction struct {
	Heading string `json:"heading"`
	Text    string `json:"text"`
}

type NutritionItem struct {
	Name      string    `json:"name"`
	Thumbnail string    `json:"thumbnail"`
	Quantity  float64   `json:"quantity"`
	Unit      string    `json:"unit"`
	Nutrients Nutrients `json:"nutrients"` // per 100 g, not for Quantity
}

type Nutrients struct {
	Energy   float64 `json:"energy"`
	Carbs    float64 `json:"carbs"`
	Proteins float64 `json:"proteins"`
	Fats     float64 `json:"fats"`
}

type ShoppingItem struct {
	Name string `json:"name"`
}

type Product struct {
	Name      string           `json:"name"`
	Brand     string           `json:"-"`
	Image     string           `json:"image"`
	Unit      string           `json:"unit"`
	Nutrients ProductNutrients `json:"nutrients"`
	SourceURL string           `json:"-"` // Open Food Facts page, which must be credited
}

// ProductNutrients are per 100 g or ml; nil means unknown.
type ProductNutrients struct {
	Energy   *float64 `json:"energy"`
	Carbs    *float64 `json:"carbs"`
	Proteins *float64 `json:"proteins"`
	Fats     *float64 `json:"fats"`
}

// ─── Ingredient nutrition ────────────────────────────────────────────────────

type IngredientRow struct {
	Ingredient         // Nutrients is nil when unknown
	Grams      float64 // 0 when unknown
	Per100g    bool    // Nutrients are per 100 g because the weight is unknown
}

type IngredientSummary struct {
	Rows  []IngredientRow
	Grams float64    // 0 unless every ingredient is in grams
	Total *Nutrients // nil unless every ingredient could be calculated
}

// IngredientSummary adds up the ingredients. Recipes from older app versions
// have no totals per ingredient; those are calculated from the per-100 g values
// in the Nutrition section, which lists the same items in the same order but
// leaves out items without nutrition data.
func (r Recipe) IngredientSummary() IngredientSummary {
	var ingredients []Ingredient
	var nutrition []NutritionItem
	for _, s := range r.Sections {
		switch s.Title {
		case "Ingredients":
			ingredients = s.Ingredients
		case "Nutrition":
			nutrition = s.Items
		}
	}

	var sum IngredientSummary
	var total Nutrients
	allGrams, allKnown := true, true
	for _, ing := range ingredients {
		row := IngredientRow{Ingredient: ing}
		gramsPerUnit := ing.GramsPerUnit
		if gramsPerUnit == 0 && (ing.Unit == "grams" || ing.Unit == "g") {
			gramsPerUnit = 1
		}
		if quantity, err := strconv.ParseFloat(ing.Quantity, 64); err == nil {
			row.Grams = quantity * gramsPerUnit
		}
		sum.Grams += row.Grams
		allGrams = allGrams && row.Grams > 0

		if len(nutrition) > 0 && nutrition[0].Name == ing.Name && nutrition[0].Unit == ing.Unit {
			n := nutrition[0].Nutrients
			nutrition = nutrition[1:]
			if row.Nutrients == nil {
				row.Per100g = row.Grams == 0
				if !row.Per100g {
					f := row.Grams / 100
					n = Nutrients{n.Energy * f, n.Carbs * f, n.Proteins * f, n.Fats * f}
				}
				row.Nutrients = &n
			}
		}
		if n := row.Nutrients; n != nil && !row.Per100g {
			total = Nutrients{total.Energy + n.Energy, total.Carbs + n.Carbs, total.Proteins + n.Proteins, total.Fats + n.Fats}
		} else {
			allKnown = false
		}
		sum.Rows = append(sum.Rows, row)
	}
	if !allGrams {
		sum.Grams = 0
	}
	if allKnown && len(sum.Rows) > 0 {
		sum.Total = &total
	}
	return sum
}

// ShareDescription is the text under the title in link previews: the key facts
// first, because chat apps cut it short, then the description or the ingredients.
func (r Recipe) ShareDescription() string {
	sum := r.IngredientSummary()
	var facts []string
	if r.TotalTime > 0 {
		facts = append(facts, round(r.TotalTime, 1)+" min")
	}
	if r.Portions > 0 {
		if sum.Total != nil {
			facts = append(facts, round(sum.Total.Energy/r.Portions, 0)+" kcal per portion")
		}
		facts = append(facts, plural(r.Portions, "portion"))
	}

	text := strings.TrimSpace(r.Description)
	if text == "" && len(sum.Rows) > 0 {
		names := make([]string, len(sum.Rows))
		for i, row := range sum.Rows {
			names[i] = row.Name
		}
		text = "With " + strings.Join(names, ", ")
	}

	var parts []string
	if len(facts) > 0 {
		parts = append(parts, strings.Join(facts, " · "))
	}
	if text != "" {
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "A recipe shared from Platify, the free calorie counter and recipe app."
	}
	return strings.Join(parts, " | ")
}

// LinkStatus tells an AI that opens its own link that the link is right.
func (r Recipe) LinkStatus() string {
	return fmt.Sprintf("Valid Platify recipe link (format v%s): %s, %s, %s.", recipeLinkVersion,
		plural(r.Portions, "portion"),
		plural(float64(len(r.Sections[0].Ingredients)), "ingredient"),
		plural(float64(len(r.Sections[1].Directions)), "step"))
}

// ─── Template helpers ────────────────────────────────────────────────────────

var youtubeLink = regexp.MustCompile(
	`^(?:https?://)?(?:(?:www\.|m\.)?youtube(?:-nocookie)?\.com/(?:watch\?(?:[^#]*&)?v=|embed/|shorts/|live/)|youtu\.be/)([\w-]{11})(?:[?&#/].*)?$`)

// youtubeEmbed returns the embeddable URL for a YouTube link, or "" for any other link.
func youtubeEmbed(link string) string {
	m := youtubeLink.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	return "https://www.youtube-nocookie.com/embed/" + m[1]
}

// round renders f with at most the given number of decimals.
func round(f float64, decimals int) string {
	p := math.Pow10(decimals)
	return strconv.FormatFloat(math.Round(f*p)/p, 'f', -1, 64)
}

// plural renders a count with its noun, such as "1 portion" or "2.5 portions".
func plural(n float64, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return round(n, 1) + " " + noun
}

// assetVersion goes into the stylesheet addresses, so that browsers don't use
// cached styles from before a deploy.
var assetVersion = strconv.FormatInt(time.Now().Unix(), 36)

func templateFuncMap() template.FuncMap {
	return template.FuncMap{
		"assetVersion": func() string { return assetVersion },
		"youtubeEmbed": youtubeEmbed,
		// dict builds a map from key-value pairs for passing props to components.
		//   Usage: {{template "hero-image" (dict "Src" .Image "Alt" .Name)}}
		"dict": func(pairs ...any) map[string]any {
			m := make(map[string]any, len(pairs)/2)
			for i := 0; i < len(pairs)-1; i += 2 {
				m[pairs[i].(string)] = pairs[i+1]
			}
			return m
		},
		"round": round,
		// roundQty rounds a numeric quantity to 2 decimals; other text is unchanged.
		"roundQty": func(qty string) string {
			f, err := strconv.ParseFloat(qty, 64)
			if err != nil {
				return qty
			}
			return round(f, 2)
		},
		// formatFloat renders a float without trailing zeros.
		"formatFloat": func(f float64) string {
			if f == float64(int(f)) {
				return fmt.Sprintf("%d", int(f))
			}
			return fmt.Sprintf("%.1f", f)
		},
		// inc adds 1 (used for 1-based step numbering).
		"inc": func(i int) int {
			return i + 1
		},
	}
}

// loadTemplates walks templates/ and parses every .html file into a single
// template set. Components use {{define "name"}} blocks; pages reference them
// via {{template "name" .}}.
func loadTemplates() *template.Template {
	tmpl := template.New("").Funcs(templateFuncMap())

	err := filepath.Walk("templates", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".html") {
			if _, err := tmpl.ParseFiles(path); err != nil {
				return fmt.Errorf("parsing %s: %w", path, err)
			}
		}
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to load templates: %v", err)
	}

	return tmpl
}

// ─── API client ──────────────────────────────────────────────────────────────

func fetchRecipe(id string) (*Recipe, error) {
	url := apiBase() + "/api/v1/recipes/" + id
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// The API answers 400 for a malformed recipe ID.
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var rr RecipeResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return nil, err
	}
	return &rr.ContentJSON.Recipe, nil
}

// Common product IDs are short numbers; barcodes have 8 to 14 digits.
var (
	barcode  = regexp.MustCompile(`^\d{8,14}$`)
	commonID = regexp.MustCompile(`^\d{1,7}$`)
)

var openFoodFactsBase = "https://world.openfoodfacts.org"

// fetchOpenFoodFacts looks up a product by barcode.
// shortcut: no cache, and Open Food Facts limits requests per IP; cache results if this page gets busy
func fetchOpenFoodFacts(code string) (*Product, error) {
	url := openFoodFactsBase + "/api/v3/product/" + code +
		"?fields=product_name,brands,image_front_url,product_quantity_unit,nutriments"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Platify/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Open Food Facts returned status %d", resp.StatusCode)
	}

	var data struct {
		Product struct {
			Name       string         `json:"product_name"`
			Brands     string         `json:"brands"`
			Image      string         `json:"image_front_url"`
			Unit       string         `json:"product_quantity_unit"`
			Nutriments map[string]any `json:"nutriments"`
		} `json:"product"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	p := data.Product
	nutrient := func(key string) *float64 {
		if v, ok := p.Nutriments[key].(float64); ok {
			return &v
		}
		return nil
	}
	// Values are per 100 ml for liquids, but the unit is often missing.
	unit := "g or ml"
	if p.Unit == "g" || p.Unit == "ml" {
		unit = p.Unit
	}
	name := html.UnescapeString(p.Name) // names are stored HTML-escaped
	if name == "" {
		name = "Product " + code
	}
	return &Product{
		Name:  name,
		Brand: html.UnescapeString(p.Brands),
		Image: p.Image,
		Unit:  unit,
		Nutrients: ProductNutrients{
			Energy:   nutrient("energy-kcal_100g"),
			Carbs:    nutrient("carbohydrates_100g"),
			Proteins: nutrient("proteins_100g"),
			Fats:     nutrient("fat_100g"),
		},
		SourceURL: "https://world.openfoodfacts.org/product/" + code,
	}, nil
}

func fetchProduct(id string) (*Product, error) {
	if barcode.MatchString(id) {
		return fetchOpenFoodFacts(id)
	}

	url := apiBase() + "/api/v1/commonproduct/" + id
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var product Product
	if err := json.NewDecoder(resp.Body).Decode(&product); err != nil {
		return nil, err
	}
	// The API answers 200 with an empty product for an unknown ID.
	if product.Name == "" {
		return nil, nil
	}
	// Without a photo the API sends only the folder ("p400/").
	if product.Image == "" || strings.HasSuffix(product.Image, "/") {
		product.Image = ""
	} else {
		// Image paths are relative; the browser needs the public host, not API_BASE_URL.
		product.Image = "https://platify.eu/api/" + product.Image
	}
	return &product, nil
}

// ─── Handlers ────────────────────────────────────────────────────────────────

func handleHome(c *gin.Context) {
	c.HTML(http.StatusOK, "home", nil)
}

func handleRecipe(c *gin.Context) {
	id := c.Param("id")

	recipe, err := fetchRecipe(id)
	if err != nil {
		log.Printf("fetchRecipe(%q): %v", id, err)
		renderError(c, http.StatusInternalServerError,
			"Could not load recipe",
			"The recipe could not be loaded. Please try again later.")
		return
	}
	if recipe == nil {
		renderError(c, http.StatusNotFound,
			"Recipe not found",
			"This recipe does not exist or is no longer available.")
		return
	}

	c.HTML(http.StatusOK, "recipe", recipe)
}

// handleRecipeLink shows the recipe in a link made by an AI, see recipelink.go.
func handleRecipeLink(c *gin.Context) {
	query := c.Request.URL.RawQuery
	recipe, errors, newer := parseRecipeLink(recipeLinkBase + query)
	if newer {
		errors = []string{"The link has a newer format version than this website supports. Use v=" + recipeLinkVersion + "."}
	}
	if len(errors) > 0 {
		// Not 400: many AI browsing tools hide the page then, and with it the errors.
		c.HTML(http.StatusOK, "invalid-link", gin.H{
			"Errors":  errors,
			"Message": aiFeedback(errors),
			"Version": recipeLinkVersion,
		})
		return
	}
	recipe.Link = &RecipeLink{
		URL: recipeLinkBase + query,
		// html/template blocks unknown schemes; the fixed prefix makes this one safe.
		AppURL: template.URL("platify://recipes/new?" + query),
	}
	c.HTML(http.StatusOK, "recipe", recipe)
}

func handleProduct(c *gin.Context) {
	id := c.Param("id")

	product, err := fetchProduct(id)
	if err != nil {
		log.Printf("fetchProduct(%q): %v", id, err)
		renderError(c, http.StatusInternalServerError,
			"Could not load product",
			"The product could not be loaded. Please try again later.")
		return
	}
	if product == nil {
		renderError(c, http.StatusNotFound,
			"Product not found",
			"This product does not exist or is no longer available.")
		return
	}

	c.HTML(http.StatusOK, "product", product)
}

// handleExampleRecipe renders the recipe page using testdata/example_recipe.json.
// Only registered in non-release mode (GIN_MODE != release).
func handleExampleRecipe(c *gin.Context) {
	data, err := os.ReadFile("testdata/example_recipe.json")
	if err != nil {
		renderError(c, http.StatusInternalServerError, "Example not found", "Could not read testdata/example_recipe.json.")
		return
	}
	var rr RecipeResponse
	if err := json.Unmarshal(data, &rr); err != nil {
		renderError(c, http.StatusInternalServerError, "Example invalid", "Could not parse testdata/example_recipe.json.")
		return
	}
	c.HTML(http.StatusOK, "recipe", rr.ContentJSON.Recipe)
}

// handleExampleProduct renders the product page using testdata/example_product.json.
// Only registered in non-release mode (GIN_MODE != release).
func handleExampleProduct(c *gin.Context) {
	data, err := os.ReadFile("testdata/example_product.json")
	if err != nil {
		renderError(c, http.StatusInternalServerError, "Example not found", "Could not read testdata/example_product.json.")
		return
	}
	var product Product
	if err := json.Unmarshal(data, &product); err != nil {
		renderError(c, http.StatusInternalServerError, "Example invalid", "Could not parse testdata/example_product.json.")
		return
	}
	c.HTML(http.StatusOK, "product", product)
}

func handlePrivacyPolicy(c *gin.Context) {
	c.File("prev-website/privacy-policy/index.html")
}

func handleFAQ(c *gin.Context) {
	c.HTML(http.StatusOK, "faq", nil)
}

func handleContact(c *gin.Context) {
	c.HTML(http.StatusOK, "contact", nil)
}

func handleDeleteAccount(c *gin.Context) {
	c.HTML(http.StatusOK, "delete-account", nil)
}

func handleHowItWorks(c *gin.Context) {
	c.HTML(http.StatusOK, "how-it-works", nil)
}

func handleAI(c *gin.Context) {
	c.HTML(http.StatusOK, "ai", nil)
}

func renderError(c *gin.Context, status int, title, message string) {
	c.HTML(status, "error", gin.H{
		"Title":   title,
		"Message": message,
	})
}

// ─── Main ────────────────────────────────────────────────────────────────────

// noindex keeps a page out of search results. Do not also block these pages in
// robots.txt: crawlers must load a page to see this header.
func noindex(c *gin.Context) {
	c.Header("X-Robots-Tag", "noindex")
}

func newRouter() *gin.Engine {
	router := gin.Default()
	router.SetHTMLTemplate(loadTemplates())
	router.Static("/static", "./static")

	// Gin does not answer HEAD for GET routes; link checkers and uptime monitors use it.
	get := func(path string, handlers ...gin.HandlerFunc) {
		router.Match([]string{http.MethodGet, http.MethodHead}, path, handlers...)
	}

	get("/", handleHome)
	get("/recipes/new", noindex, handleRecipeLink)
	get("/recipes/:id", noindex, handleRecipe)
	get("/products/:id", noindex, handleProduct)
	get("/privacy-policy", handlePrivacyPolicy)
	get("/faq", handleFAQ)
	get("/contact", handleContact)
	get("/how-it-works", handleHowItWorks)
	get("/delete-account", handleDeleteAccount)
	get("/ai", handleAI)

	// file serving for app-ads.txt (for ad monetization compliance)
	get("/app-ads.txt", func(c *gin.Context) {
		c.File("static/app-ads.txt")
		c.Header("Content-Type", "text/plain")
	})

	// Digital Asset Links: lets Android verify the app for this domain
	router.StaticFile("/.well-known/assetlinks.json", "static/assetlinks.json")

	router.StaticFile("/favicon.ico", "static/favicon.ico")
	router.StaticFile("/robots.txt", "static/robots.txt")
	router.StaticFile("/sitemap.xml", "static/sitemap.xml")
	router.StaticFile("/llms.txt", "static/llms.txt")

	router.NoRoute(func(c *gin.Context) {
		renderError(c, http.StatusNotFound,
			"Page not found",
			"This page does not exist or has moved.")
	})

	// Dev-only: preview the recipe/product pages with local example data.
	if gin.Mode() != gin.ReleaseMode {
		router.GET("/recipes/_example", handleExampleRecipe)
		log.Printf("Dev route registered: GET /recipes/_example")
		router.GET("/products/_example", handleExampleProduct)
		log.Printf("Dev route registered: GET /products/_example")
	}

	return router
}

func main() {
	router := newRouter()
	addr := listenAddr()
	log.Printf("Platify website listening on %s", addr)
	if err := router.Run(addr); err != nil {
		log.Fatal(err)
	}
}

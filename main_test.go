package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestYoutubeEmbed(t *testing.T) {
	const want = "https://www.youtube-nocookie.com/embed/bb1GohjaYPk"
	for link, want := range map[string]string{
		"https://www.youtube.com/watch?v=bb1GohjaYPk":            want,
		"https://m.youtube.com/watch?list=x&v=bb1GohjaYPk&t=3":   want,
		"https://www.youtube.com/embed/bb1GohjaYPk?si=SqpRNQEEJ": want,
		"https://youtube.com/shorts/bb1GohjaYPk":                 want,
		"https://youtu.be/bb1GohjaYPk?t=3":                       want,
		"youtu.be/bb1GohjaYPk":                                   want,
		"https://evil.com/embed/bb1GohjaYPk":                     "",
		"https://youtube.com.evil.com/embed/bb1GohjaYPk":         "",
		"https://evil.com/?u=https://youtu.be/bb1GohjaYPk":       "",
		"javascript:alert(1)":                                    "",
	} {
		if got := youtubeEmbed(link); got != want {
			t.Errorf("youtubeEmbed(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestRecipePage(t *testing.T) {
	render := func(r Recipe) string {
		var b strings.Builder
		if err := loadTemplates().ExecuteTemplate(&b, "recipe", r); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	sections := []Section{{Title: "Ingredients", Ingredients: []Ingredient{
		{Name: "Flour", Quantity: "0.30000000000000004", Unit: "kg"},
		{Name: "Salt", Quantity: "a pinch"},
	}}}

	full := render(Recipe{Name: "Bread", Portions: 4, TotalTime: 90, Sections: sections})
	for _, want := range []string{`data-base="4"`, "90 min", ">0.3</span> kg", "placeholder-img", ">a pinch</span>"} {
		if !strings.Contains(full, want) {
			t.Errorf("full recipe: missing %q", want)
		}
	}

	bare := render(Recipe{Name: "Bread", Sections: sections})
	for _, unwanted := range []string{`id="portions"`, "cooking-info", "nutrition-total"} {
		if strings.Contains(bare, unwanted) {
			t.Errorf("bare recipe: unexpected %q", unwanted)
		}
	}
}

func TestIngredientSummary(t *testing.T) {
	oil := NutritionItem{Name: "Oil", Unit: "grams", Nutrients: Nutrients{Energy: 828, Fats: 92}}
	egg := NutritionItem{Name: "Egg", Unit: "piece", Nutrients: Nutrients{Energy: 140}}
	recipe := func(ings []Ingredient, items ...NutritionItem) Recipe {
		return Recipe{Sections: []Section{{Title: "Ingredients", Ingredients: ings}, {Title: "Nutrition", Items: items}}}
	}

	got := recipe([]Ingredient{{Name: "Oil", Quantity: "200", Unit: "grams"}}, oil).IngredientSummary()
	if got.Grams != 200 || got.Total == nil || got.Total.Energy != 1656 || got.Total.Fats != 184 {
		t.Errorf("grams only: got %+v, total %+v", got, got.Total)
	}

	// An item without nutrition and one without a known weight: no totals.
	got = recipe([]Ingredient{{Name: "Sauce", Quantity: "1", Unit: "serving"}, {Name: "Egg", Quantity: "4", Unit: "piece"}, {Name: "Oil", Quantity: "200", Unit: "grams"}}, egg, oil).IngredientSummary()
	if got.Grams != 0 || got.Total != nil {
		t.Errorf("mixed: unexpected totals %+v", got)
	}
	if got.Rows[0].Nutrients != nil || !got.Rows[1].Per100g || got.Rows[1].Nutrients.Energy != 140 || got.Rows[2].Nutrients.Energy != 1656 {
		t.Errorf("mixed: wrong rows %+v", got.Rows)
	}
}

func TestProductPageShowsZeroNutrients(t *testing.T) {
	var b strings.Builder
	energy, fats := 88.0, 0.0
	p := Product{Name: "Potatoes", Nutrients: ProductNutrients{Energy: &energy, Fats: &fats}}
	if err := loadTemplates().ExecuteTemplate(&b, "product", p); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Nutrition per 100 g", "88 kcal", "<td>0 g</td>", "<td>Unknown</td>"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestFetchOpenFoodFacts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/product/12345678":
			w.Write([]byte(`{"product":{"product_name":"M&amp;M","product_quantity_unit":"ml","nutriments":{"energy-kcal_100g":44,"fat_100g":0}}}`))
		case "/api/v3/product/87654321":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	defer func(base string) { openFoodFactsBase = base }(openFoodFactsBase)
	openFoodFactsBase = srv.URL

	p, err := fetchProduct("12345678")
	if err != nil {
		t.Fatal(err)
	}
	n := p.Nutrients
	if p.Name != "M&M" || p.Unit != "ml" || *n.Energy != 44 || n.Fats == nil || *n.Fats != 0 || n.Carbs != nil {
		t.Errorf("unexpected product %+v", p)
	}
	if p, err := fetchProduct("00000000"); p != nil || err != nil {
		t.Errorf("unknown barcode: got %v, %v", p, err)
	}
	if _, err := fetchProduct("87654321"); err == nil {
		t.Error("rate limited: want an error, not a missing product")
	}
}

func TestIngredientTotalsFromApp(t *testing.T) {
	// The Nutrition section holds per-100 g values and must not override the totals.
	r := Recipe{Sections: []Section{
		{Title: "Ingredients", Ingredients: []Ingredient{
			{Name: "Egg", Quantity: "4", Unit: "piece", GramsPerUnit: 50, Nutrients: &Nutrients{Energy: 280}},
			{Name: "Stock", Quantity: "1", Unit: "serving", GramsPerUnit: 50, Nutrients: &Nutrients{Energy: 20}},
		}},
		{Title: "Nutrition", Items: []NutritionItem{{Name: "Egg", Unit: "piece", Nutrients: Nutrients{Energy: 140}}}},
	}}
	got := r.IngredientSummary()
	if got.Grams != 250 || got.Total == nil || got.Total.Energy != 300 || got.Rows[0].Per100g {
		t.Errorf("got %+v, total %+v", got, got.Total)
	}
}

func TestProductPath(t *testing.T) {
	for code, want := range map[string]string{
		"3017620422003": "/products/3017620422003",
		"common-12":     "/products/12",
		"12":            "",
		"custom-abc":    "",
		"common-../x":   "",
		"":              "",
	} {
		if got := (Ingredient{Code: code}).ProductPath(); got != want {
			t.Errorf("ProductPath(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestIngredientThumbnails(t *testing.T) {
	t.Setenv("API_BASE_URL", "http://internal.example") // must not reach the browser
	var r Recipe
	if err := json.Unmarshal([]byte(`{"name":"Bread","sections":[{"title":"Ingredients","ingredients":[
		{"name":"Spread","code":"3017620422003","thumbnail":"https://evil.example/a.jpg"},
		{"name":"Pepper","code":"common-206"},
		{"name":"Salt","code":"custom-abc","thumbnail":"https://evil.example/b.jpg"},
		{"name":"Water","thumbnail":"https://evil.example/c.jpg"}]}]}`), &r); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := loadTemplates().ExecuteTemplate(&b, "recipe", r); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, code := range []string{"3017620422003", "common-206"} {
		if want := `<img src="https://platify.eu/api/v1/thumbnail/` + code + `"`; !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	if n := strings.Count(page, "/api/v1/thumbnail/"); n != 2 {
		t.Errorf("got %d thumbnails, want 2", n)
	}
	if strings.Contains(page, "internal.example") {
		t.Error("internal API address is on the page")
	}
	if strings.Contains(page, "evil.example") {
		t.Error("image link from the recipe JSON is on the page")
	}
}

func TestSearchIndexing(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/recipes/1":
			w.Write([]byte(`{"content_json":{"recipe":{"name":"Bread","image":"https://example.com/a.jpg?x=1&y=2"}}}`))
		case "/api/v1/commonproduct/1":
			w.Write([]byte(`{"id":1,"name":"Potato","image":"p400/potato.jpg"}`))
		case "/api/v1/commonproduct/3":
			w.Write([]byte(`{"name":"Capers","image":"p400/"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	t.Setenv("API_BASE_URL", api.URL)
	router := newRouter()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	for path, want := range map[string]struct {
		status int
		body   string
	}{
		"/recipes/1":  {200, `og:image" content="https://example.com/a.jpg?x=1&amp;y=2"`},
		"/products/1": {200, `og:image" content="https://platify.eu/api/p400/potato.jpg"`},
		"/products/3": {200, `og:image" content="https://platify.eu/static/icons/platify_share.png"`},
		"/recipes/2":  {404, "<h1>Recipe not found</h1>"},
		"/products/2": {404, "<h1>Product not found</h1>"},
	} {
		w := get(path)
		if w.Code != want.status || w.Header().Get("X-Robots-Tag") != "noindex" {
			t.Errorf("%s: status %d, X-Robots-Tag %q", path, w.Code, w.Header().Get("X-Robots-Tag"))
		}
		if body := w.Body.String(); !strings.Contains(body, want.body) || strings.Contains(body, "canonical") {
			t.Errorf("%s: missing %q or has a canonical link", path, want.body)
		}
	}

	if body := get("/recipes/1").Body.String(); !strings.Contains(body, `og:title" content="Bread"`) || !strings.Contains(body, "summary_large_image") {
		t.Error("recipe preview: want the plain recipe name and a large image")
	}

	if body := get("/faq").Body.String(); !strings.Contains(body, `/static/style.css?v=`+assetVersion+`"`) {
		t.Error("stylesheet address has no version")
	}

	sitemap := get("/sitemap.xml").Body.String()
	for _, path := range []string{"/", "/how-it-works", "/faq", "/contact", "/privacy-policy", "/delete-account", "/ai"} {
		w := get(path)
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "" {
			t.Errorf("%s: status %d, X-Robots-Tag %q", path, w.Code, w.Header().Get("X-Robots-Tag"))
		}
		if !strings.Contains(w.Body.String(), `rel="canonical" href="https://platify.eu`+path+`"`) {
			t.Errorf("%s: missing canonical link", path)
		}
		if !strings.Contains(w.Body.String(), `rel="icon" href="/favicon.ico"`) {
			t.Errorf("%s: missing favicon link", path)
		}
		if !strings.Contains(sitemap, "<loc>https://platify.eu"+path+"</loc>") {
			t.Errorf("%s: missing from sitemap", path)
		}
	}
	if w := get("/robots.txt"); w.Code != 200 || !strings.Contains(w.Body.String(), "Sitemap:") {
		t.Errorf("robots.txt: status %d", w.Code)
	}
	if w := get("/nope"); w.Code != 404 || !strings.Contains(w.Body.String(), "<h1>Page not found</h1>") {
		t.Errorf("unknown page: status %d, body %q", w.Code, w.Body.String())
	}
	if w := get("/favicon.ico"); w.Code != 200 {
		t.Errorf("favicon.ico: status %d", w.Code)
	}
}

// The self-hosted icon font holds only the icons in use, so a new icon needs a rule in fonts.css.
func TestIconsAreInFontsCSS(t *testing.T) {
	css, err := os.ReadFile("static/fonts/fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("templates/*/*.html")
	if len(files) == 0 {
		t.Fatal("no templates found")
	}
	for _, file := range files {
		html, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, icon := range regexp.MustCompile(`\bri-[a-z0-9-]+`).FindAllString(string(html), -1) {
			if !strings.Contains(string(css), "."+icon+"::before") {
				t.Errorf("%s: %s is missing from fonts.css", file, icon)
			}
		}
	}
}

func TestShareDescription(t *testing.T) {
	ingredients := []Section{{Title: "Ingredients", Ingredients: []Ingredient{
		{Name: "Egg", Quantity: "4", Unit: "piece", Nutrients: &Nutrients{Energy: 280}},
		{Name: "Bread", Quantity: "100", Unit: "grams", Nutrients: &Nutrients{Energy: 250}},
	}}}
	// Without nutrition for every ingredient there is no reliable kcal value.
	unknown := []Section{{Title: "Ingredients", Ingredients: []Ingredient{{Name: "Egg"}}}}
	for want, r := range map[string]Recipe{
		"25 min · 265 kcal per portion · 2 portions | Quick lunch.":              {Description: "Quick lunch.", TotalTime: 25, Portions: 2, Sections: ingredients},
		"530 kcal per portion · 1 portion | With Egg, Bread":                     {Portions: 1, Sections: ingredients},
		"4 portions | With Egg":                                                  {Portions: 4, Sections: unknown},
		"Quick lunch.":                                                           {Description: "Quick lunch."},
		"A recipe shared from Platify, the free calorie counter and recipe app.": {},
	} {
		if got := r.ShareDescription(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

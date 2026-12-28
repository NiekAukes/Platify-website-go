package main

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestParseRecipeLink(t *testing.T) {
	data, err := os.ReadFile("testdata/recipe-link-examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct {
		Name   string
		Link   string
		JSON   ContentJSON
		Errors []string
		Newer  bool
	}
	if err := json.Unmarshal(data, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples) == 0 {
		t.Fatal("no examples")
	}
	for _, e := range examples {
		t.Run(e.Name, func(t *testing.T) {
			recipe, errors, newer := parseRecipeLink(e.Link)
			if newer != e.Newer || !reflect.DeepEqual(errors, e.Errors) {
				t.Errorf("newer %v, errors %q\nwant  %v, errors %q", newer, errors, e.Newer, e.Errors)
			}
			if !reflect.DeepEqual(recipe, e.JSON.Recipe) {
				t.Errorf("got  %+v\nwant %+v", recipe, e.JSON.Recipe)
			}
		})
	}
}

func TestRecipeLinkPages(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s", r.URL)
	}))
	defer api.Close()
	t.Setenv("API_BASE_URL", api.URL)
	router := newRouter()
	get := func(path string) (*httptest.ResponseRecorder, string) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w, html.UnescapeString(w.Body.String())
	}

	const rest = "&portions=1&i=Water~200~ml~200~0~0~0~0&step=Boil&end=1"
	for path, want := range map[string][]string{
		"/recipes/new?v=1&name=%3Cb%3ETea" + rest: {
			"Valid Platify recipe link (format v1): 1 portion, 1 ingredient, 1 step.",
			"AI estimates",
			`href="platify://recipes/new?v=1&name=%3Cb%3ETea` + rest + `"`,
			`data-copy="https://platify.eu/recipes/new?v=1&name=%3Cb%3ETea` + rest + `"`,
			"https://play.google.com/store/apps/details",
		},
		"/recipes/new?v=1&name=Mac+&+%3Cb%3Echeese" + rest: {
			"<h1>Invalid Platify recipe link</h1>",
			`Unknown part " <b>cheese". Write "&" inside text as %26.</li>`,
			"has errors:\n- Unknown part",
		},
		"/recipes/new?v=2": {"newer format version", "Supported versions: 1."},
		"/recipes/new":     {`"v" is missing.`, "Supported versions: 1."},
	} {
		w, body := get(path)
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "noindex" {
			t.Errorf("%s: status %d, X-Robots-Tag %q", path, w.Code, w.Header().Get("X-Robots-Tag"))
		}
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: missing %q", path, s)
			}
		}
		if raw := w.Body.String(); strings.Contains(raw, "<b>") || strings.Contains(raw, "ZgotmplZ") {
			t.Errorf("%s: unescaped HTML or a blocked address", path)
		}
	}

	_, guide := get("/ai")
	link := regexp.MustCompile(`(?m)^https:.*&end=1$`).FindString(guide)
	if _, errors, newer := parseRecipeLink(link); link == "" || errors != nil || newer {
		t.Errorf("/ai: example %q has errors %q", link, errors)
	}
	if w, body := get("/llms.txt"); w.Code != 200 || !strings.Contains(body, "https://platify.eu/ai") {
		t.Errorf("llms.txt: status %d", w.Code)
	}
}

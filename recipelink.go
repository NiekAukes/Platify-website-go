package main

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// The app has the same parser (recipeLink.ts). Both must pass
// recipe-link-examples.json, so change the rules and messages in both.

const (
	recipeLinkVersion   = "1"
	recipeLinkBase      = "https://platify.eu/recipes/new?"
	maxRecipeLinkLength = 10000 // nginx must allow longer request lines than its default 8 KB
)

var (
	ingredientFields = []string{"name", "quantity", "unit", "grams", "kcal", "protein", "carbs", "fat"}
	singleParams     = []string{"v", "name", "portions", "desc", "active", "total", "end"}
	repeatableParams = []string{"tag", "i", "step"}

	// The colors a tag can have. Links use their names, so never rename one.
	tagColorNames = []string{"green", "teal", "blue", "indigo", "purple", "pink", "red", "orange"}
	tagColors     = map[string]Tag{
		"green":  {LightColor: "#009E60", DarkColor: "#80EF80"},
		"teal":   {LightColor: "#0D9488", DarkColor: "#5EEAD4"},
		"blue":   {LightColor: "#3B82F6", DarkColor: "#93C5FD"},
		"indigo": {LightColor: "#6366F1", DarkColor: "#A5B4FC"},
		"purple": {LightColor: "#A855F7", DarkColor: "#C084FC"},
		"pink":   {LightColor: "#c5286c", DarkColor: "#FFC5D3"},
		"red":    {LightColor: "#EF4444", DarkColor: "#FCA5A5"},
		"orange": {LightColor: "#DAA520", DarkColor: "#FDBA74"},
	}

	linkNumber  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	linkVersion = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// parseLinkNumber returns NaN unless text is digits, optionally with a point and more digits.
func parseLinkNumber(text string) float64 {
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || !linkNumber.MatchString(text) {
		return math.NaN()
	}
	return n
}

func decodeLinkPart(text string) (string, bool) {
	s, err := url.QueryUnescape(text)
	return s, err == nil && utf8.ValidString(s)
}

func splitFields(value string) []string {
	fields := strings.Split(value, "~")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
}

// linkLabel names an item in error messages, such as `Ingredient 3 "Butter"`.
func linkLabel(kind string, index int, name string) string {
	label := fmt.Sprintf("%s %d", kind, index+1)
	if name != "" {
		label += ` "` + name + `"`
	}
	return label
}

func parseLinkIngredient(value string, index int) (Ingredient, []string) {
	fields := splitFields(value)
	label := linkLabel("Ingredient", index, fields[0])
	if len(fields) != len(ingredientFields) {
		return Ingredient{}, []string{fmt.Sprintf("%s: has %d fields, expected 8 (%s).",
			label, len(fields), strings.Join(ingredientFields, "~"))}
	}

	var errors []string
	numbers := make([]float64, len(fields))
	for i, field := range ingredientFields {
		numbers[i] = parseLinkNumber(fields[i])
		above := ""
		valid := numbers[i] >= 0
		if field == "quantity" || field == "grams" {
			above = " above 0"
			valid = numbers[i] > 0
		}
		if fields[i] == "" {
			errors = append(errors, fmt.Sprintf("%s: %s is empty.", label, field))
		} else if field != "name" && field != "unit" && !valid {
			errors = append(errors, fmt.Sprintf(`%s: %s is "%s", expected a number%s, such as 1.5.`,
				label, field, fields[i], above))
		}
	}
	if len(errors) > 0 {
		return Ingredient{}, errors
	}

	name, unit := fields[0], fields[2]
	quantity, grams := numbers[1], numbers[3]
	kcal, protein, carbs, fat := numbers[4], numbers[5], numbers[6], numbers[7]
	macros := protein + carbs + fat
	macroKcal := 4*protein + 4*carbs + 9*fat
	macroText := fmt.Sprintf("%s g protein, %s g carbs and %s g fat", fields[5], fields[6], fields[7])
	switch {
	case kcal > 900:
		errors = append(errors, fmt.Sprintf("%s: %s kcal per 100 g is impossible, pure fat has 900. Give kcal per 100 g, not kJ.", label, fields[4]))
	case macros > 101:
		errors = append(errors, fmt.Sprintf("%s: %s is together more than 100 g. Give all values per 100 g.", label, macroText))
	case kcal < 0.5*macroKcal-20:
		errors = append(errors, fmt.Sprintf("%s: %s kcal per 100 g is too low for %s. Give all values per 100 g.", label, fields[4], macroText))
	// The 7 leaves room for alcohol.
	case kcal > macroKcal+7*max(0, 100-macros)+20:
		errors = append(errors, fmt.Sprintf("%s: %s kcal per 100 g is too high for %s. Give all values per 100 g.", label, fields[4], macroText))
	}
	if unit == "g" && grams != quantity {
		errors = append(errors, fmt.Sprintf("%s: quantity is %s g but grams is %s. They must be equal when the unit is g.", label, fields[1], fields[3]))
	}

	if unit == "g" {
		unit = "grams" // the app's own gram unit
	}
	return Ingredient{
		Name:         name,
		Quantity:     strconv.FormatFloat(quantity, 'f', -1, 64),
		Unit:         unit,
		GramsPerUnit: grams / quantity,
		Nutrients: &Nutrients{
			Energy:   kcal * grams / 100,
			Carbs:    carbs * grams / 100,
			Proteins: protein * grams / 100,
			Fats:     fat * grams / 100,
		},
	}, errors
}

func parseLinkStep(value string, index int) (Direction, []string) {
	fields := splitFields(value)
	step := Direction{Text: fields[len(fields)-1]}
	if len(fields) > 2 {
		return step, []string{fmt.Sprintf("Step %d: has %d fields, expected Text or Heading~Text.", index+1, len(fields))}
	}
	if step.Text == "" {
		return step, []string{fmt.Sprintf("Step %d: the text is empty.", index+1)}
	}
	if len(fields) == 2 {
		step.Heading = fields[0]
	}
	return step, nil
}

func parseLinkTag(value string, index int) (Tag, []string) {
	fields := splitFields(value)
	label := linkLabel("Tag", index, fields[0])
	if len(fields) > 2 {
		return Tag{}, []string{fmt.Sprintf("%s: has %d fields, expected Name or Name~color.", label, len(fields))}
	}
	if fields[0] == "" {
		return Tag{}, []string{label + ": the name is empty."}
	}
	color := "green"
	if len(fields) == 2 && fields[1] != "" {
		color = fields[1]
	}
	tag, ok := tagColors[color]
	if !ok {
		last := len(tagColorNames) - 1
		return Tag{}, []string{fmt.Sprintf(`%s: color is "%s", expected %s or %s.`,
			label, color, strings.Join(tagColorNames[:last], ", "), tagColorNames[last])}
	}
	tag.Name = fields[0]
	return tag, nil
}

// parseRecipeLink reads a recipe from a link made by an AI, or lists everything
// wrong with it. newer means that the link has a later format version.
func parseRecipeLink(link string) (recipe Recipe, errors []string, newer bool) {
	link, _, _ = strings.Cut(link, "#")
	_, query, _ := strings.Cut(link, "?")

	type part struct {
		raw, key, value string
		keyOK, valueOK  bool
	}
	var parts []part
	version := ""
	hasVersion := false
	// Not url.ParseQuery: it drops parameters that contain ";".
	for _, raw := range strings.Split(query, "&") {
		if raw == "" {
			continue
		}
		p := part{raw: raw}
		key, value, _ := strings.Cut(raw, "=")
		p.key, p.keyOK = decodeLinkPart(key)
		p.value, p.valueOK = decodeLinkPart(value)
		p.value = strings.TrimSpace(p.value)
		parts = append(parts, p)
		if p.keyOK && p.key == "v" && !hasVersion {
			hasVersion = true
			if p.valueOK {
				version = p.value
			}
		}
	}

	if version == "" {
		return recipe, []string{`"v" is missing. Start the link with v=1.`}, false
	}
	if version != recipeLinkVersion {
		if linkVersion.MatchString(version) {
			return recipe, nil, true
		}
		return recipe, []string{fmt.Sprintf(`"v" is "%s", expected 1.`, version)}, false
	}

	report := func(format string, args ...any) {
		errors = append(errors, fmt.Sprintf(format, args...))
	}

	// UTF-16 units, because the app counts those.
	if length := len(recipeLinkBase) + len(utf16.Encode([]rune(query))); length > maxRecipeLinkLength {
		report("The link has %d characters, the maximum is %d. Shorten the steps.", length, maxRecipeLinkLength)
	}

	values := map[string][]string{}
	broken := map[string]bool{} // already reported, so not missing
	for _, p := range parts {
		single := slices.Contains(singleParams, p.key)
		switch {
		case !p.keyOK || !p.valueOK:
			shown := []rune(p.raw)
			report(`Invalid percent-encoding in "%s". Write "%%" inside text as %%25.`, string(shown[:min(40, len(shown))]))
			if p.keyOK {
				broken[p.key] = true
			}
		case !single && !slices.Contains(repeatableParams, p.key):
			// Chat apps add parameters of their own, but always with a value.
			if p.value == "" {
				report(`Unknown part "%s". Write "&" inside text as %%26.`, p.key)
			}
		case p.value == "":
			// Counts as missing.
		case single && len(values[p.key]) > 0:
			report(`"%s" appears more than once.`, p.key)
		default:
			values[p.key] = append(values[p.key], p.value)
		}
	}

	missing := func(key string) bool { return len(values[key]) == 0 && !broken[key] }
	first := func(key string) string {
		if len(values[key]) == 0 {
			return ""
		}
		return values[key][0]
	}
	number := func(key string, limit float64) float64 {
		text := first(key)
		if text == "" {
			return 0
		}
		n := parseLinkNumber(text)
		if !(n > 0 && n <= limit) {
			most := ""
			if !math.IsInf(limit, 1) {
				most = " and at most " + round(limit, 0)
			}
			report(`"%s" is "%s", expected a number above 0%s.`, key, text, most)
		}
		return n
	}

	if missing("name") {
		report(`"name" is missing. Add the recipe name.`)
	}
	if missing("portions") {
		report(`"portions" is missing. Add the number of portions.`)
	}
	for _, key := range []string{"name", "desc"} {
		if strings.Contains(first(key), "~") {
			report(`"%s" contains "~", which can't be used in text.`, key)
		}
	}
	recipe.Name = first("name")
	recipe.Description = first("desc")
	recipe.Tags = []Tag{}
	for i, value := range values["tag"] {
		tag, errs := parseLinkTag(value, i)
		recipe.Tags = append(recipe.Tags, tag)
		errors = append(errors, errs...)
	}
	recipe.Portions = number("portions", 100)
	recipe.ActiveTime = number("active", math.Inf(1))
	recipe.TotalTime = number("total", math.Inf(1))

	if missing("i") {
		report(`"i" is missing. Add at least one ingredient.`)
	}
	var ingredients []Ingredient
	for i, value := range values["i"] {
		ingredient, errs := parseLinkIngredient(value, i)
		ingredients = append(ingredients, ingredient)
		errors = append(errors, errs...)
	}
	if missing("step") {
		report(`"step" is missing. Add at least one step.`)
	}
	var directions []Direction
	for i, value := range values["step"] {
		step, errs := parseLinkStep(value, i)
		directions = append(directions, step)
		errors = append(errors, errs...)
	}
	if missing("end") {
		report(`"end=1" is missing. The link was probably cut off.`)
	} else if end := first("end"); end != "" && end != "1" {
		report(`"end" is "%s", expected 1.`, end)
	}

	if len(errors) > 0 {
		return Recipe{}, errors, false
	}
	recipe.Sections = []Section{
		{Title: "Ingredients", Ingredients: ingredients},
		{Title: "Directions", Directions: directions},
	}
	return recipe, nil, false
}

// aiFeedback is what the user sends back to the AI when its link is wrong.
func aiFeedback(errors []string) string {
	return "This Platify recipe link (format v" + recipeLinkVersion + ") has errors:\n- " +
		strings.Join(errors, "\n- ") +
		"\nFix every error and give me the complete corrected link."
}

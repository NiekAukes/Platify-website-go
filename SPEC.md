# Recipe links made by AI

## Summary

A user asks any AI chat for a recipe. The AI answers with a link that contains the whole recipe as readable text:

```
https://platify.eu/recipes/new?v=1&name=Fluffy+pancakes&portions=2&i=Flour~200~g~200~364~10~76~1&step=...&end=1
```

Opening the link shows the recipe on the normal recipe page. The user can just look, match ingredients to real products, or save it. There is no upload, account or server storage.

The work spans two repos: **Platify** (this app) and **Platify-website-go**. The backend doesn't change.

### Goals

- Works with any AI chat, by pasting instructions copied from the app.
- An AI with web access can find the instructions itself when asked to "make a Platify recipe for this".
- An AI can check its own link by opening it. A person gets a ready-made message to send back to the AI when a link is wrong.
- Viewing saves nothing. Viewing and saving work offline.
- The user can see that nutrition values are AI estimates, and can replace them with real products.

### Non-goals

- Importing from YouTube or other sources. The import page lists AI as its only option for now.
- An AI chat inside Platify, a custom GPT or a Claude skill.
- Marking estimates after saving, in recipes or in the diary.
- Photos and videos in the link.
- Recognising a changed version of a recipe that was saved before.
- iOS universal links. iPhones use the website.

## Link format, version 1

`https://platify.eu/recipes/new?` followed by these parameters, in any order:

| Parameter | Required | Value |
|---|---|---|
| `v` | yes | `1` |
| `name` | yes | Recipe name |
| `portions` | yes | Number above 0, at most 100 |
| `desc` | no | Short description |
| `active`, `total` | no | Active and total time in minutes, above 0 |
| `tag` | no, repeatable | `Name`, or `Name~color`, such as `Dinner~orange` (below) |
| `i` | at least one | Ingredient, 8 fields separated by `~` (below) |
| `step` | at least one | `Text`, or `Heading~Text` |
| `end` | yes | `1`. Shows that the link wasn't cut off |

**Ingredient:** `name~quantity~unit~grams~kcal~protein~carbs~fat`

- `grams` is the total weight of that quantity: 2 eggs is `Egg~2~pieces~100~...`.
- The last four are **per 100 g**, because AIs know those values best. The app does the arithmetic.
- All eight fields are required. Water is `Water~200~ml~200~0~0~0~0`.

**Tag color:** `green`, `teal`, `blue`, `indigo`, `purple`, `pink`, `red` or `orange`, the colors of the app's own tag page (`TAG_COLORS` in `recipeLink.ts`). Without a color it is green. If the user already has a tag with that name, its own color wins, also before saving.

**Encoding**

- Normal percent-encoding in UTF-8. A space is `+` or `%20`.
- `~` is only a separator and can't be used in text. It never needs escaping.
- Numbers use a decimal point: digits, optionally a point and more digits. No fractions, signs or thousands separators.
- The whole link is at most 10,000 characters. nginx refuses request lines above 8 KB by default, so its limit must be raised.

A recipe with 4 ingredients and 2 steps is about 400 characters.

### Parsing

The app and the website follow the same steps. Both split the query by hand instead of using a library: Go's `url.ParseQuery` drops parameters containing `;`, and React Navigation's parser hides encoding errors.

1. Cut the link at `#`, take the part after the first `?` and split it on `&`.
2. Split each part on the first `=`, turn `+` into a space, and percent-decode. Invalid encoding is an error.
3. Check `v` before anything else. Without a supported version, no other errors are reported.
4. Trim all values. An empty value counts as missing.
5. Unknown parameters **with** a value are ignored, because chat apps add their own (`utm_source=chatgpt.com`). An unknown parameter **without** a value is an error: it nearly always comes from an unescaped `&`, as in `name=Mac & cheese`.
6. A non-repeatable parameter that appears twice is an error.
7. Collect **all** errors, not just the first.

### Checks

The recipe is refused if anything in the format is wrong, or if an ingredient is clearly impossible. Per 100 g, with `m = 4 × protein + 4 × carbs + 9 × fat`:

| Check | Catches |
|---|---|
| kcal ≤ 900 | kJ instead of kcal, values per package |
| protein + carbs + fat ≤ 101 | Values for the whole amount |
| kcal ≥ 0.5 × m − 20 | kcal per portion or per gram |
| kcal ≤ m + 7 × (100 − protein − carbs − fat, at least 0) + 20 | Macros left at 0. The 7 leaves room for alcohol |
| If the unit is `g`: `grams` equals `quantity` | Mixed-up fields |

These limits were tried on 17 values for common foods, including spirits, wine, cocoa, wheat bran and pure oil, without a false alarm. Pure sweeteners such as erythritol only pass if polyols are left out of the carbs, so the instructions say to leave out fibre and polyols.

### Error messages

Errors are in English, name the parameter, say what was found and how to fix it. They are identical in both repos:

```
Ingredient 3 "Butter": has 7 fields, expected 8 (name~quantity~unit~grams~kcal~protein~carbs~fat).
Ingredient 1 "Flour": 36 kcal per 100 g is too low for 10 g protein, 76 g carbs and 1 g fat. Give all values per 100 g.
"end=1" is missing. The link was probably cut off.
Unknown part " cheese". Write "&" inside text as %26.
```

### Versions

One version number covers the link format, the parsers and the instructions.

- Any change to the format, including a new optional parameter, gets a new version. Older parsers would silently ignore an unknown parameter.
- The app and website keep supporting **all** older versions, so links in old chats keep working.
- The instructions have a version such as `1.0`. The first number is the link format, the second goes up when only the wording changes.
- A link with a newer version than the app knows says that Platify needs an update, with a button to the Play Store.

## Behavior in the app

### Opening a link

The recipe opens on the normal recipe page with the bottom bar of public recipes:

| Situation | Bar |
|---|---|
| Not on this phone | **Save Recipe** |
| Exactly this recipe was saved before | **Open my copy** |
| Link has errors | No bar; see "Links with errors" |

- Edit is hidden, as on public recipes. **Share is hidden too**, in the header and next to the back button. After saving, sharing works as for any recipe.
- A changed recipe from the same chat is a new recipe and is saved next to the old one. Nothing is overwritten.
- Viewing and saving are free, without the ad gate, as for share links.
- Without a photo the page shows the same empty image area as other recipes without one.

### Estimated nutrition

The page encourages the user to find the real product for every ingredient.

- Under the nutrition totals is a small notice with a sparkle: "AI guessed the nutrition for 4 ingredients. Tap one to find the real product." The number counts down.
- An estimated ingredient has `≈` in place of the `|` before its kcal ("250 g ≈ 43 kcal") and a search icon on the right. Tapping anywhere on the row opens the search. A matched one has the normal `|` and a green checkmark in the same place.
- The total energy has `≈` until every ingredient is matched.
- When every ingredient is matched, the notice becomes a green checkmark with "All products found".
- If the recipe is already saved, the notice leaves out the second sentence and the rows have no search icon.
- Estimates have their own violet color, as amber already means fat. Screen readers get "AI estimate" and "Product found" for the icons.
- Saving with estimates left doesn't ask anything, the notice is enough. Estimates are saved in the recipe only, so they don't appear in search or recent items. After saving they look like any other ingredient.

### Matching an ingredient

1. The user taps an ingredient. The Add Item page opens with the title "Find product", and the ingredient name filled in and searched. The scanner and adding your own product work as usual. There is no Collections tab, as a collection can't be the product of an ingredient.
2. The user picks or scans a product. The app loads its nutrition values.
3. The recipe page returns with the product's name, code and nutrition. **Quantity, unit and grams stay as in the link.**

| Case | Result |
|---|---|
| Product has no nutrition values, or loading fails | Message on the search page or in the scanner; the user can pick another |
| Offline | Products on the phone can be found; otherwise the existing network message |
| Going back without choosing | Nothing changes |
| Tapping a matched ingredient | Search opens again, to choose another product |
| Portions were changed on the page | Matching uses the original amounts, not the scaled ones |
| Leaving the page without saving | Matches are lost |
| The recipe is already saved | Ingredients can't be matched here. The user edits their copy |

### Links with errors

The page shows:

- a title, "This recipe link has a mistake", and a short explanation in the app language
- the list of errors in English
- a **Copy message for the AI** button

The message is in English:

```
This Platify recipe link (format v1) has errors:
- Ingredient 3 "Butter": has 7 fields, expected 8 (name~quantity~unit~grams~kcal~protein~carbs~fat).
Fix every error and give me the complete corrected link.
```

A newer version shows the update message instead.

### Import recipe page

An import icon next to the + on the Recipes tab opens it. It must be in both places where the + is: the page itself and `FadingHeader`.

The page is a list of ways to import a recipe, each a card with an icon, a title and a short description. **Convert with AI** is the only one for now and opens the AI recipe page. Later sources become new cards. Sources that don't exist yet aren't shown.

### AI recipe page

Three numbered steps below each other on one scrolling page. There is no Next button: the user switches between Platify and the AI chat, and must find every step again on return.

1. **Get a recipe.** One short, general text: ask any AI chat for a recipe, or give it one from a photo, website or text, and change it until it is right.
2. **Turn it into a Platify link.** A **Copy prompt** button, with the same checkmark feedback as in `ShareRecipeSheet`. The user pastes the prompt into the same chat, and the AI answers with the link. The prompt only formats the recipe that is already there.
3. **Open the link.** The user taps the link in the chat, or pastes it here in a text field. There is no Open button: the recipe opens as soon as the field contains a link. The Gemini app doesn't open links correctly, so the prompt makes Gemini give the bare link in a code block and explain why. The page itself says nothing about Gemini.

The text field:

- Accepts AI links and normal share links.
- Takes the first `https://platify.eu/recipes/...` in the text, so a whole chat message can be pasted. Trailing `)`, `]` and `>` are removed.
- Also accepts the current server address (`getServerOrigin()`), for development.
- Opening a link clears the field, so a corrected link can be pasted right away.
- Opens a share link only once its id has all 22 characters, for people who type it.
- Without a recipe link in the text: a message under the field, half a second after the last change.

### AI instructions

The prompt of step 2. A constant in the app, because it must work in chats without web access. It doesn't link to the guide. `{language}` is the name of the app language, so an English prompt doesn't lead to an English recipe. `{tags}` is a JSON list of the user's own tag names, without those that contain `~`. Its line is left out if there are none, as on the website.

````
Platify recipe link instructions 1.0

Turn the recipe in this conversation into a Platify recipe link. Don't change its ingredients or amounts. If there is no recipe yet, ask me which one I want. Write the recipe in {language}. Reply with one clickable markdown link: [Open in Platify](LINK)

If you are Gemini, your app does not open such links correctly. Instead, put the bare LINK in a code block. Always give the code block a language label: start it with ```text. Explain in one short sentence that you can't give a direct link because the Gemini app doesn't open it correctly, and that I can copy it and paste it in Platify.

LINK is https://platify.eu/recipes/new? followed by these parameters, joined with &:
v=1 (required)
name= recipe name (required)
portions= number of portions (required)
desc= short description (optional)
active= and total= active and total time in minutes (optional)
tag= one tag, as Name or Name~color (optional, repeat for more)
i= one ingredient (repeat for each ingredient)
step= one step, as Text or Heading~Text (repeat for each step). The heading is optional: steps look good without one, so only add it where it helps
end=1 (required, always last)

Each ingredient has exactly 8 fields separated by ~
name~quantity~unit~grams~kcal~protein~carbs~fat
- grams: total weight of that quantity. 2 eggs is Egg~2~pieces~100~143~12.6~0.7~9.5
- kcal, protein, carbs, fat: your best estimate PER 100 GRAMS of the ingredient, not for the quantity used. Leave fibre and polyols out of the carbs.
- Use 0 where a value is zero. Never leave a field empty.
- Numbers: decimal point, no fractions, no ranges.

Tags:
- color is green, teal, blue, indigo, purple, pink, red, orange. Choose one that suits the tag, always in English.
- I already have these tags: {tags}. Use the ones that fit the recipe, spelled exactly like that and without a color. Only make a new tag if none of them fits.

Encoding:
- Write spaces as +
- Percent-encode every other special character in text: & is %26, + is %2B, % is %25, # is %23, ( is %28, ) is %29, " is %22, and a line break is %0A
- Never use ~ inside text.
- Keep the link under 10000 characters. Shorten the steps if needed.

Example:
https://platify.eu/recipes/new?v=1&name=Fluffy+pancakes&portions=2&desc=Quick+%26+easy+breakfast&active=10&total=25&tag=Breakfast~orange&i=Flour~200~g~200~364~10~76~1&i=Milk~300~ml~309~47~3.4~4.8~1.5&i=Egg~2~pieces~100~143~12.6~0.7~9.5&i=Butter~1~tbsp~14~717~0.9~0.1~81&step=Batter~Whisk+the+flour%2C+milk+and+eggs+until+smooth.&step=Fry+in+butter+for+2+minutes+per+side+%28medium+heat%29.&end=1

Before you reply, check that every ingredient has 8 fields. Give the complete link again after every change. Keep everything you write besides the link very short: one sentence at most, without explaining the format or repeating the recipe.

If you are Claude, don't open the link on your own. Below the link, offer in one short, friendly sentence to:
- check the link. If I say yes, open it: the page says whether it is valid and lists what to fix.
- find the actual products for the ingredients in the Platify database. This is still being built and isn't live yet. Say so when you offer it, and don't try it or make up products.
Ask this as normal text, not with a tool for asking questions.
````

## Design: app

### Navigation (`app/Router.tsx`, `ViewRecipePage.tsx`)

`ViewRecipe` gets a third mode:

```ts
export type ViewRecipePageParamList =
    | { recipe: Recipe | string }
    | { sharedId: string }
    | { link: string; match?: { itemId: number; product: FoodRefinedItemType } };
```

- The Android link filter already covers `/recipes/`, so there is no native change. `/recipes/new` already arrives as `sharedId: "new"`, which can't be a real id (those have 22 characters).
- `getLinking` gets a `getStateFromPath` that calls the default one. If the last route is `ViewRecipe` with `sharedId: "new"`, it replaces its params with `{ link: path }`, the raw path including the query.
- `getId` returns the `sharedId` or the `link`. The same link then opens once, and another one opens on top.
- New screens: `ImportRecipe` and `ImportAiRecipe`.

### `recipeLink.ts` (new, project root next to `helpers.ts`)

```ts
export const RECIPE_LINK_VERSION = 1;
export type RecipeLinkResult =
    | { status: "ok"; title: string; json: any } // public recipe JSON
    | { status: "invalid"; errors: string[] }
    | { status: "newer" };
export function parseRecipeLink(link: string): RecipeLinkResult;
export function findRecipeLink(text: string): { sharedId: string } | { link: string } | null;
export const aiInstructions = (language: string, tags?: string[]) => `...`;
export const aiFeedback = (errors: string[]) => `...`;
```

`parseRecipeLink` returns the same JSON as a public recipe, so the existing `fromPublicRecipeJson` creates the items, codes and sections:

- `grams_per_unit = grams / quantity`
- `nutrientsTotal = value per 100 g × grams / 100`
- the unit `g` becomes `grams`, which the app uses for its gram unit
- the color name of a tag becomes its light and dark color. `useSharedRecipe` replaces a tag by the user's own tag with the same name, and `addTagToRecipe` does the same when saving

### `useSharedRecipe`

Gets the link as a second argument: `useSharedRecipe(sharedId?, link?)`.

- For a link, `load` parses instead of fetching, and marks all items as `estimated`.
- The recipe's key is `link:` plus the SHA-256 of the parsed JSON. It is based on the content, so parameters added by chat apps don't matter. It is stored in the existing `importedFrom` column and is also used as `version`, so Update is never offered. **No migration.**
- `importRecipe` stays the same, including its save order.
- New in the result: `linkErrors`, `needsUpdate` and `matchItem(itemId, product)`.

`matchItem` replaces the item in `shared.items`: the product's `code`, `name` and `nutrients`, `nutrientsTotal` calculated from the original grams, `label` (the name the AI gave), `linkOnly: true` and `estimated: false`. With `linkOnly`, saving never changes the product on the phone.

### Ingredients

- `fromPublicRecipeJson` marks every ingredient `linkOnly`, so saving creates no products. `ItemsField` opens the product page of a `custom-` ingredient with the name and nutrition from the recipe.
- `CollectionItem` gets an optional `estimated`. It only exists in memory, like `linkOnly`, and is never saved.
- `CollectionItemCard` shows `≈` and the icon, in the new theme colors `aiEstimate` and `productFound`. `CollectionNutrients` gets an optional `estimated` for the `≈` in the total. `estimated: false` means matched, `undefined` that the recipe isn't from an AI link.
- `IngredientsField` shows the notice (`EstimateNotice`), and passes a new optional `onMatch(itemId)` through `ItemsField` to `CollectionItemCard`, which uses it instead of `onView`. It goes through `RecipeSectionRenderer`. It passes the id, because the displayed items may be scaled.

### `AddItemPage` and `ScanItemPage`

- Finding a product uses the Add Item page, with a new action `{ type: "match", link, itemId, name }`. `SearchBar` gets an optional `initialValue`.
- Loads the chosen product from the phone (`getCachedItem`), else with `getCommonItem` or `getFullItem`, and passes it through `refineFoodItem`. No values means the "no nutrition" message. The scanner does the same with the product it found.
- Both return with `popTo("ViewRecipe", { link, match })`. `popTo` finds the page through `getId`, so `link` must be the same string.

### `ImportRecipePage` (new)

The list of options. Uses the `ItemTypeCard` of `ChooseItemTypePage`, moved to its own file in `components/cards`. Needs a new import icon in `components/icons`.

### `ImportAiRecipePage` (new)

The three steps. Uses `CopyButton` with `aiInstructions`, and `findRecipeLink` to navigate to `ViewRecipe` with its result.

### Texts

Add all new texts to `locales/en.ts` and `nl.ts`. Update the `ViewRecipe` paragraph in `CLAUDE.md` with the third mode and this link format.

## Design: website

### `GET /recipes/new`

A fixed route next to `/recipes/:id`, with `noindex` as there. It parses the raw query with a new `recipelink.go` and never calls the API.

**Valid:** the existing `recipe` template, plus:

- a status line for agents: "Valid Platify recipe link (format v1): 2 portions, 4 ingredients, 2 steps."
- a note that the recipe comes from the link, and that nutrition values are AI estimates
- **Open in Platify** (`platify://recipes/new?<raw query>`), **Copy link**, and a Play Store link. Without the app, a `platify://` link does nothing, so the store link must be visible next to it.

`html/template` blocks `platify://` addresses. Use `template.URL` with that fixed prefix, only for this button.

**Invalid:** a page titled "Invalid Platify recipe link" with the errors as a plain list, a **Copy message for the AI** button and the message itself as visible text.

- The status is **200**, not 400. Many AI browsing tools only report "error 400" and hide the page, which would hide the very feedback the agent needs.
- Everything is in the HTML from the server, because agents often don't run JavaScript. Only the copy buttons need it.
- An unknown version says which versions are supported.

All values go through `html/template` as text. Nothing from the link becomes a link or an image.

### `GET /ai`

The guide for an AI that is asked to "make a Platify recipe for this" without instructions.

- Shows the same instructions as the app, with "the language of the user" for `{language}`.
- Search engines may index it. Title and description mention "Platify recipe link", "AI", "ChatGPT" and "Claude".
- Add it to `sitemap.xml` and the footer, and add `/llms.txt` with a short description of Platify and a link to the guide.

## Order of work

1. **Website:** parser, `/recipes/new`, `/ai`, `/llms.txt`; deploy. Links then already work in any browser.
2. **App:** parser, recipe page, matching, import page.

An older app opens these links as "This recipe doesn't exist or is no longer shared". So release the app before promoting `/ai`.

## Decisions

| Decision | Why | Rejected |
|---|---|---|
| `https://platify.eu` link | Chats don't make `platify://` clickable; Android already opens it | Own scheme only |
| Readable parameters | Short, little escaping, clear errors per line | JSON in one parameter (2-3× longer, one mistake breaks all); accepting both |
| Query, not `#fragment` | The website must read it to give feedback; React Navigation garbles fragments | Fragment, which would keep recipes out of server logs |
| Estimates per 100 g from the AI | Works offline; AIs know these values and are poor at arithmetic | No nutrition; only product matching; totals per ingredient |
| Estimates marked only before saving, with matching | User's choice | Mark after saving through a `custom-estimate-` code (was recommended); diary marks |
| Estimates saved in the recipe only | User's choice. Guesses don't belong between your own products, and disappear with the recipe | Custom products (built first, then changed); hidden products; matching automatically on save; requiring a match for every ingredient |
| Small notice, with an icon on each row | User's choice, from [four designs](https://claude.ai/artifact/XQsaLEm6Kpy3C3CmhH3bRV) | Colored notice with progress bar and button, and a label on each row (built first, then changed); a button on each row; estimates grouped together |
| Find products on the Add Item page | User's choice. Same layout, with the scanner and own products | A separate, simpler search page (built first, then changed) |
| Match by tapping | No searches for people who only look | Review step on Save; automatic suggestions |
| Save without a question when estimates are left | User's choice | Warning with **Save anyway** and **Find products** (built, then removed); confirming every ingredient |
| Strict, with all errors at once | User's choice: no wrong data, and the AI can fix it in one go | Lenient with warnings (was recommended) |
| AI picks a tag color by name, and gets the user's own tags | User's choice. Every name has a readable light and dark color | One color for all (built first, then changed); hex codes |
| Refuse impossible values | Catches the usual AI mistakes | Format only; warnings |
| Website shows the full recipe | The parser is needed for the feedback anyway, and computers see the recipe | Simple landing page (chosen first, then changed) |
| Changed recipe is a new recipe | Never overwrites | Matching by name; an id from the AI |
| Complete instructions without a link | Works in every chat | Only a link; both |
| Versioned link, parsers and instructions | Old links and old app versions keep working | Unversioned, only extending |
| Newer version asks for an update | Fits strict checking | Trying anyway |
| Import page is a list of options, with AI as the only one | User's choice. More sources later, such as YouTube | All sources as sections on one page (built first, then changed); button on the add-recipe page; sheet from the + |
| Recipe first, then a separate prompt for the link | User's choice. The recipe can be corrected in normal text before it becomes a link | One prompt that makes the recipe and the link (built first, then changed) |
| Open a link as soon as it is entered | User's choice | An Open button (built first, then changed) |
| Gemini gives a bare link to copy, and explains why | Its app doesn't open links correctly | The same markdown link for every AI; a note on the page (built first, then changed) |
| Claude makes its offer as normal text | User's choice | Tappable options through its question tool (tried, then changed back) |
| Claude offers to check the link | User's choice. Only Claude can open it, and doing so unasked isn't friendly | Every AI that can open pages checks the link by itself (built first, then changed) |
| Claude offers to find products, and says it isn't live yet | User's choice. Work in progress | Leaving it out until it works |
| The three steps on one page | The user leaves the app halfway and must find the steps again | Wizard with Next buttons |
| Share hidden until saved | User's choice | Sharing the same link (was recommended) |
| No ad gate | Same as share links | Gate on Save |

## Testing

**Shared examples.** One file, `recipe-link-examples.json`, is copied to both repos. It holds links with the expected JSON, or the exact expected errors. Both parsers run all of them, which keeps the two in step. It covers:

- the example from the instructions, and a minimal recipe
- `+`, `%20`, accents, emoji, `%0A`, `;`, and an encoded `&`, `+` and `#`
- `utm_source` added at the end
- cut-off links: halfway a step, halfway a `%` code, and just before `end`
- an unescaped `&`, `%` and `#`
- missing, empty, repeated and extra fields; `1/2`, `1,5` and `-1`
- each plausibility check just inside and just outside its limit; spirits, oil, salt and water
- versions: missing, `0`, `2` and `abc`
- 10,000 and 10,001 characters

**App, automated**

- `recipeLink.test.ts`: the shared examples; the example inside `aiInstructions` is valid; `findRecipeLink` with a chat message, a markdown link, a share link, another site and no link.
- `useSharedRecipe.test.tsx`: viewing saves nothing and fetches nothing; saving stores the `link:` key; the same recipe with `utm_source` finds the copy; a changed recipe doesn't; matching keeps the grams and sets `linkOnly`.
- `ViewRecipePage.test.tsx`: no Share or Edit; the note counts down while matching; matching after changing the portions uses the original amount; errors and the copied message; the update message.
- `getLinking`: a link becomes `{ link }` with Tabs below it; normal share links still give `{ sharedId }`.
- `database.test.ts`: saving a matched product leaves that product unchanged.

Run `npx jest`, `npm run lint` and `npx tsc --noEmit`.

**Website, automated:** the shared examples; status 200 and visible errors for an invalid link; HTML in a name is escaped; the `platify://` button isn't blocked by the template; `/recipes/new` makes no API call; the example on `/ai` is valid.

**By hand**

1. Follow the three steps in ChatGPT, Claude and Gemini with five different recipes each, including a long one, one in Dutch, one from a photo and one pasted as text. Check that the link has the same ingredients and amounts as the recipe in the chat. In the Gemini app, check that the link comes in a code block with a language label and an explanation, and opens after pasting. In Claude, on the phone and on the web, check that the link comes first, that it then offers in one short sentence to check the link instead of doing so by itself, and says that finding products isn't live yet. Also paste the prompt into an empty chat: the AI should ask for a recipe. Count how many links are valid the first time, and adjust the instructions if needed.
2. Send the copied error message back and check that the AI repairs the link.
3. Tap links in each chat app on Android, with Platify closed and open. Also try the in-app browsers and the website's Open in Platify button.
4. Ask an AI with web access to "make a Platify recipe for this" without instructions.
5. Match, save, edit the copy and add it to the diary. Repeat in airplane mode without matching.
6. Check the new pages in light and dark mode, with large text and with TalkBack.

## Known limits

- Some AI tools only open addresses that came from the user or a search result, so they may refuse to check a link they just wrote. The copied error message covers that case. Not tested yet.
- An AI only finds `/ai` if its search does. That takes time after publishing and can't be guaranteed.
- Until `large_client_header_buffers` is raised in the backend's `nginx.conf` (such as `4 16k`), links above about 8 KB get a bare nginx error page on the website, even though they are valid.
- Recipes opened on the website end up in the server's access logs, as part of the address. Opening in the app sends nothing.
- Anyone can put any text on a platify.eu page this way. It is shown as plain text, isn't indexed and says that it comes from the link.
- Free users can add recipes through links without seeing an ad.

## Deferred

- YouTube and other sources on the import page
- Finding the actual products in the Platify database from the AI chat. The prompt already announces it to Claude; update the prompt when it is live
- Marking estimates after saving
- iOS universal links, once there is an iOS release
- Sharing an AI recipe without saving it

## Implementation notes

Round 1, app. The tests by hand are still to do.

- `recipe-link-examples.json` is in the root of this repo. The website's parser has to give exactly the same errors, in the same order.
- `quantity` and `grams` must be above 0. The app divides by them.
- For each ingredient only the first failing kcal/macro check is reported, as one mistake often fails several.
- `findRecipeLink` also removes punctuation, quotes and `*` or `` ` `` after a link, so `**[Open](link)**.` works.
- The recipe's key is only known after parsing, so `useSharedRecipe` looks for a saved copy with the key in `shared.version`.
- A product that can't be loaded and one without nutrition values show the same message: `getCommonItem` doesn't tell them apart.
- `database.test.ts` got no new case: it already covers `linkOnly`, which matched products use.
- `ScanItemPage` and `ImportRecipePage` have no automated tests yet.

Round 2, website.

- The link limit went from 7,500 to 10,000 characters in both parsers, the instructions and the shared examples.
- The examples are in `testdata/recipe-link-examples.json`, an exact copy of the app's file.
- A newer version gets the same page as other errors, with the supported version. The website has no update to offer.
- `/ai` uses the app's current instruction text, which is slightly shorter about step headings than the text above.

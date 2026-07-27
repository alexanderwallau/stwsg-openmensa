package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// canteenIDs maps canteen slugs to the location IDs used by the MaxManager API.
var canteenIDs = map[string]string{
	"mensa-ar":   "3",
	"mensa-us":   "1",
	"bistro-ar":  "5",
	"food-court": "2",
	"leo-pb":     "8",
	"leo-enc":    "4",
}

// CanteenInfo holds static metadata for a canteen.
type CanteenInfo struct {
	Name      string
	Address   string
	City      string
	Phone     string
	Latitude  float64
	Longitude float64
	// Hours contains opening hours for Mon–Sun (index 0=Mon … 6=Sun).
	// An empty string means closed that day.
	Hours [7]string
}

// canteenInfoMap holds the static metadata for each canteen.
var canteenInfoMap = map[string]CanteenInfo{
	"mensa-ar": {
		Name:      "Mensa AR",
		Address:   "Adolf-Reichwein-Straße 2a, 57068 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.9158,
		Longitude: 7.9963,
		Hours:     [7]string{"11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:00", "", ""},
	},
	"mensa-us": {
		Name:      "Mensa US",
		Address:   "Hölderlinstraße 3, 57076 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.8703,
		Longitude: 8.0219,
		Hours:     [7]string{"11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:00", "", ""},
	},
	"bistro-ar": {
		Name:      "Bistro AR",
		Address:   "Adolf-Reichwein-Straße 2a, 57068 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.9158,
		Longitude: 7.9963,
		Hours:     [7]string{"09:00-16:00", "09:00-16:00", "09:00-16:00", "09:00-16:00", "09:00-15:00", "", ""},
	},
	"food-court": {
		Name:      "Food Court",
		Address:   "Adolf-Reichwein-Straße 2a, 57068 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.9158,
		Longitude: 7.9963,
		Hours:     [7]string{"11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:30", "11:00-14:00", "", ""},
	},
	"leo-pb": {
		Name:      "Leo PB",
		Address:   "Paul-Bonatz-Straße 9-11, 57076 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.8758,
		Longitude: 8.0218,
		Hours:     [7]string{"11:00-14:00", "11:00-14:00", "11:00-14:00", "11:00-14:00", "11:00-14:00", "", ""},
	},
	"leo-enc": {
		Name:      "Leo ENC",
		Address:   "Hölderlinstraße 3, 57076 Siegen",
		City:      "Siegen",
		Phone:     "+49 271 740-0",
		Latitude:  50.9055,
		Longitude: 7.9827,
		Hours:     [7]string{"11:00-14:00", "11:00-14:00", "11:00-14:00", "11:00-14:00", "11:00-14:00", "", ""},
	},
}

const maxManagerURL = "https://sw-siegen-spl87.maxmanager.xyz/inc/ajax-php_konnektor.inc.php"

// Meal holds a single menu item and its metadata.
type Meal struct {
	Title        string
	Allergens    []string
	Additives    []string
	StudentPrice int // euro cents
	StaffPrice   int // euro cents
	GuestPrice   int // euro cents
}

// Category holds a named group of meals.
type Category struct {
	Title string
	Meals []*Meal
}

// weekMonday returns the Monday of the ISO week containing t.
func weekMonday(t time.Time) time.Time {
	weekday := int(t.Weekday())
	if weekday == 0 {
		weekday = 7 // Sunday → 7
	}
	return t.AddDate(0, 0, -(weekday - 1))
}

// FetchMenu downloads and parses the menu for a given canteen and date.
// date must be in YYYY-MM-DD format.
func FetchMenu(canteen, date string) ([]*Category, error) {
	id, ok := canteenIDs[canteen]
	if !ok {
		return nil, fmt.Errorf("unknown canteen %q", canteen)
	}

	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil, fmt.Errorf("parse date: %w", err)
	}
	thisWeek := weekMonday(t)
	nextWeek := thisWeek.AddDate(0, 0, 7)

	// Build the request body with a fixed parameter order.
	// The MaxManager server requires "func" to appear first in the POST body.
	body := fmt.Sprintf("func=make_spl&locId=%s&date=%s&lang=de&startThisWeek=%s&startNextWeek=%s",
		id, date, thisWeek.Format("2006-01-02"), nextWeek.Format("2006-01-02"))
	req, err := http.NewRequest(http.MethodPost, maxManagerURL, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "stwsg-openmensa/1.0 (+https://github.com/alexanderwallau/stwsg-openmensa)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	return parseMenuHTML(string(respBody))
}

// tokenRe matches either an HTML tag or a text node.
// Group 1: closing slash; Group 2: tag name; Group 3: raw attrs; Group 4: text content.
var tokenRe = regexp.MustCompile(`(?s)<(/?)\s*(\w[\w-]*)([^>]*)>|([^<]+)`)

// langRe extracts the lang attribute value from a tag's raw attributes.
var langRe = regexp.MustCompile(`\blang=['"]([^'"]+)['"]`)

// Parser mode constants.
const (
	mInit     = "INIT"
	mNewCat   = "NEW_CAT"
	mMealName = "MEAL_NAME"
	mPrice    = "PRICE"
)

type mensaParser struct {
	cats          []*Category
	currCat       *Category
	currMeal      *Meal
	mode          string
	mealNameRead  bool
	mealPriceRead bool
	supDepth      int // tracks <sup> nesting while reading a meal name
}

// flushCat appends the current meal (if any) to the current category,
// then appends the category to the result list.
func (p *mensaParser) flushCat() {
	if p.currCat == nil {
		return
	}
	if p.currMeal != nil {
		p.currCat.Meals = append(p.currCat.Meals, p.currMeal)
		p.currMeal = nil
	}
	if len(p.currCat.Meals) > 0 {
		p.cats = append(p.cats, p.currCat)
	}
	p.currCat = nil
}

// flushMeal appends the current meal to the current category.
func (p *mensaParser) flushMeal() {
	if p.currMeal == nil {
		return
	}
	if p.currMeal.Title == "" {
		p.currMeal = nil
		return
	}
	if p.currCat == nil {
		p.currCat = &Category{Title: "Sonstiges"}
	}
	p.currCat.Meals = append(p.currCat.Meals, p.currMeal)
	p.currMeal = nil
}

// extractLangCodes parses allergen/additive codes from the lang attribute.
func extractLangCodes(rawAttrs string) []string {
	m := langRe.FindStringSubmatch(rawAttrs)
	if m == nil {
		return nil
	}
	var codes []string
	for _, code := range strings.Split(m[1], ",") {
		code = strings.TrimSpace(code)
		if code != "" {
			codes = append(codes, code)
		}
	}
	return codes
}

// tag processes an opening HTML tag.
func (p *mensaParser) tag(tag, rawAttrs string) {
	// While reading a meal name, <sup> tags mark inline allergen codes to skip.
	// Any other tag ends the meal name.
	if p.mode == mMealName {
		if tag == "sup" {
			p.supDepth++
			return
		}
		// Non-sup tag: finalize the meal name.
		if p.currMeal != nil {
			p.currMeal.Title = strings.TrimSpace(p.currMeal.Title)
			if p.currMeal.Title != "" {
				p.mealNameRead = true
			}
		}
		p.mode = mInit
	}

	switch {
	case strings.Contains(rawAttrs, "gruppenname"):
		// New category header found.
		p.flushCat()
		p.mode = mNewCat

	case strings.Contains(rawAttrs, "splMeal"):
		// New meal entry found; allergen/additive codes are in the lang attribute.
		p.flushMeal()
		codes := extractLangCodes(rawAttrs)
		p.currMeal = &Meal{Allergens: codes}
		p.mealNameRead = false
		p.mealPriceRead = false
		p.supDepth = 0
		p.mode = mInit

	case tag == "span" && strings.Contains(rawAttrs, "font-size:20px") &&
		!p.mealNameRead && p.currMeal != nil:
		// Meal name span — only read the first occurrence per meal.
		p.supDepth = 0
		p.mode = mMealName

	case tag == "span" && strings.Contains(rawAttrs, "font-size:16px") &&
		!p.mealPriceRead && p.currMeal != nil:
		// Price span — only read the first occurrence per meal.
		p.mode = mPrice
	}
}

// closingTag processes a closing HTML tag.
func (p *mensaParser) closingTag(tag string) {
	switch tag {
	case "sup":
		if p.supDepth > 0 {
			p.supDepth--
		}
	case "span":
		if p.mode == mMealName {
			if p.currMeal != nil {
				p.currMeal.Title = strings.TrimSpace(p.currMeal.Title)
				if p.currMeal.Title != "" {
					p.mealNameRead = true
				}
			}
			p.mode = mInit
		}
	}
}

var priceDigitRe = regexp.MustCompile(`\d`)

// parsePrice extracts all digits from a price string and returns euro cents.
// e.g. "3,50" → 350, "10,00" → 1000
func parsePrice(s string) int {
	n := 0
	for _, d := range priceDigitRe.FindAllString(s, -1) {
		n = n*10 + int(d[0]-'0')
	}
	return n
}

// parsePriceTriple parses a string of the form "€ X,XX / Y,YY / Z,ZZ"
// (with possible non-breaking spaces) into student/staff/guest prices in cents.
// Food Court / Bistro list a single price with no "/"; that price applies to all roles.
func parsePriceTriple(s string) (student, staff, guest int) {
	parts := strings.SplitN(s, "/", 3)
	if len(parts) == 1 {
		p := parsePrice(parts[0])
		return p, p, p
	}
	if len(parts) >= 1 {
		student = parsePrice(parts[0])
	}
	if len(parts) >= 2 {
		staff = parsePrice(parts[1])
	}
	if len(parts) >= 3 {
		guest = parsePrice(parts[2])
	}
	return
}

// data processes a text node, respecting the current parser mode.
func (p *mensaParser) data(raw string) {
	s := html.UnescapeString(strings.TrimSpace(raw))
	if s == "" {
		return
	}
	switch p.mode {
	case mNewCat:
		p.currCat = &Category{Title: s}
		p.mode = mInit
	case mMealName:
		// Skip text inside <sup> elements (allergen code annotations).
		if p.supDepth == 0 && p.currMeal != nil {
			if p.currMeal.Title != "" {
				p.currMeal.Title += " "
			}
			p.currMeal.Title += s
		}
	case mPrice:
		// Comma = German decimal separator; matches both "2,30 / 3,90 / 4,30" and single "7,30".
		if p.currMeal != nil && strings.Contains(s, ",") {
			stu, sta, gue := parsePriceTriple(s)
			p.currMeal.StudentPrice = stu
			p.currMeal.StaffPrice = sta
			p.currMeal.GuestPrice = gue
			p.mealPriceRead = true
			p.mode = mInit
		}
	}
}

// parseMenuHTML tokenises the MaxManager HTML fragment and extracts meal data.
func parseMenuHTML(htmlStr string) ([]*Category, error) {
	p := &mensaParser{mode: mInit}
	for _, m := range tokenRe.FindAllStringSubmatch(htmlStr, -1) {
		closing, tag, attrs, text := m[1], strings.ToLower(m[2]), m[3], m[4]
		if text != "" {
			p.data(text)
		} else if closing == "" && tag != "" {
			p.tag(tag, attrs)
		} else if closing == "/" && tag != "" {
			p.closingTag(tag)
		}
	}
	p.flushCat()
	return p.cats, nil
}

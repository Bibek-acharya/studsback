package college

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const maxCollegeRecommendations = 30

// noBudgetLimit is the top of the fee question: "Rs 3 lakh or more".
const noBudgetLimit = 300000

// unknownScore stands in for a part nobody has data for, so an empty profile
// ranks below a proven fit and above a proven misfit.
const unknownScore = 50

// recommendWeights are the parts of the overall match, in percent.
var recommendWeights = struct{ Course, Fees, Place, Quality, Type, Campus int }{25, 25, 20, 15, 10, 5}

// recommendCandidate is one college with everything the match reads.
type recommendCandidate struct {
	ID            int64 // negative for an institution account with no college row, as in comparisons
	InstitutionID uint
	Name          string
	Location      string
	Province      string // set when the account names it; otherwise read from Location
	Type          string
	Logo          string
	Affiliation   string
	Verified      bool
	Programs      []recommendProgram
	Facilities    []string
	Claims        string // the institution's own questionnaire answers, as raw JSON
	Ratings       map[string]float64
	Rating        float64
	Reviews       int
	Scholarships  int
}

type recommendProgram struct {
	Name        string
	Level       string
	Field       string
	Duration    string
	YearlyFee   int // 0 when not listed
	Eligibility string
	Shifts      []string
}

func (s *Service) RecommendColleges(req CollegeRecommenderRequest) ([]CollegeRecommendationResult, error) {
	candidates, err := s.repo.FindRecommendationCandidates()
	if err != nil {
		return nil, err
	}
	results := make([]CollegeRecommendationResult, 0, len(candidates))
	for _, candidate := range candidates {
		if result, ok := matchCollege(candidate, req); ok {
			results = append(results, result)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].MatchScore != results[j].MatchScore {
			return results[i].MatchScore > results[j].MatchScore
		}
		return results[i].Rating > results[j].Rating
	})
	return results[:min(len(results), maxCollegeRecommendations)], nil
}

// ---- Reading a college's programs ----

var (
	plusTwoLevel  = regexp.MustCompile(`(?i)\+2|higher secondary|plus two|grade 1[12]`)
	aLevel        = regexp.MustCompile(`(?i)\ba[\s-]?levels?\b`)
	diplomaLevel  = regexp.MustCompile(`(?i)diploma|ctevt|\bpcl\b`)
	postGraduate  = regexp.MustCompile(`(?i)post\s?-?graduate`)
	bachelorWord  = regexp.MustCompile(`(?i)^(bachelor|under\s?-?graduate)`)
	bachelorShort = regexp.MustCompile(`^(B\.?\s?[A-Z]|MBBS|LL\.?B)`)
	masterWord    = regexp.MustCompile(`(?i)^(master|post\s?-?graduate)`)
	masterShort   = regexp.MustCompile(`^(M\.?\s?[A-Z]|LL\.?M)`)
)

// programLevel mirrors levelOf in the frontend's compareData.ts.
func programLevel(level, name string) string {
	for _, value := range []string{level, name} {
		switch {
		case plusTwoLevel.MatchString(value):
			return "+2"
		case aLevel.MatchString(value):
			return "A Level"
		case diplomaLevel.MatchString(value) && !postGraduate.MatchString(value):
			return "Diploma"
		case bachelorWord.MatchString(value) || bachelorShort.MatchString(value):
			return "Bachelor"
		case masterWord.MatchString(value) || masterShort.MatchString(value):
			return "Master"
		}
	}
	return ""
}

type fieldRule struct {
	field string
	match *regexp.Regexp
}

// The first rule that matches wins, so the narrow names come before the broad ones.
var (
	plusTwoFields = []fieldRule{
		{"law", regexp.MustCompile(`(?i)\blaw\b`)},
		{"hum", regexp.MustCompile(`(?i)humanit|\barts?\b|education|social`)},
		{"mgmt", regexp.MustCompile(`(?i)management|\bmgmt\b|commerce|business|hotel|account`)},
		{"sci", regexp.MustCompile(`(?i)science|biology|physics`)},
	}
	degreeFields = []fieldRule{
		{"law", regexp.MustCompile(`(?i)\bll\.?\s?[bm]\b|\blaws?\b`)},
		{"eng", regexp.MustCompile(`(?i)^[bm]\.?\s?e\b|^[bm]\.?\s?tech|^[bm]\.?\s?arch|architect`)},
		{"it", regexp.MustCompile(`(?i)\b(bit|bitm|bim|bca|mit|mca|mim|csit)\b|computer (science|application)|computing|information|software|data science|artificial intelligence|cyber|\bit\b`)},
		{"eng", regexp.MustCompile(`(?i)engineering`)},
		{"hum", regexp.MustCompile(`(?i)^[bm]\.?\s?a\b|\b[bm]\.?s\.?w\b|\b[bm]\.?\s?ed\b|humanit|\barts?\b|social|sociolog|education|journalism`)},
		{"mgmt", regexp.MustCompile(`(?i)\b(bba|bbs|bbm|bhm|bttm|mba|mbs|mbm|mhm|mttm)\b|\b(bba|mba)[-\s]|management|business|hotel|tourism|commerce|financ|account|marketing`)},
		{"sci", regexp.MustCompile(`(?i)^[bm]\.?\s?sc|science|biolog|physics|chemistry|nursing|pharm|\bmbbs\b|\bbds\b|health|medic|agricultur|forestry`)},
	}
)

func programField(level, name string) string {
	rules := degreeFields
	if level == "+2" {
		rules = plusTwoFields
	}
	for _, rule := range rules {
		if rule.match.MatchString(name) {
			return rule.field
		}
	}
	return ""
}

var (
	numberPattern = regexp.MustCompile(`\d+(\.\d+)?`)
	shiftPatterns = map[string]*regexp.Regexp{
		"Morning": regexp.MustCompile(`(?i)\bmorning\b`),
		"Day":     regexp.MustCompile(`(?i)\bday\b`),
		"Evening": regexp.MustCompile(`(?i)\bevening\b`),
	}
)

// yearlyFee reads a listed fee as rupees a year, or 0 when it is not one plain
// amount. The course form asks for "Fees / Year", so a bare number is a year.
func yearlyFee(fee, duration string) int {
	lower := strings.ToLower(strings.ReplaceAll(fee, ",", ""))
	numbers := numberPattern.FindAllString(lower, -1)
	if len(numbers) != 1 {
		return 0
	}
	amount, _ := strconv.ParseFloat(numbers[0], 64)
	if strings.Contains(lower, "lakh") || strings.Contains(lower, "lac") {
		amount *= 100000
	}
	switch {
	case strings.Contains(lower, "month"):
		amount *= 12
	case strings.Contains(lower, "sem"):
		amount *= 2
	case strings.Contains(lower, "total") || strings.Contains(lower, "full course"):
		years, _ := strconv.ParseFloat(numberPattern.FindString(duration), 64)
		if years == 0 || strings.Contains(strings.ToLower(duration), "month") {
			return 0
		}
		amount /= years
	}
	return int(math.Round(amount))
}

// firstPrograms reads the first source that names any program: later ones
// repeat it with less detail.
func firstPrograms(sources ...[]byte) []recommendProgram {
	for _, source := range sources {
		var programs []recommendProgram
		seen := map[string]bool{}
		for _, item := range jsonItems(source) {
			name := firstText(item, "courseName", "globalCourseTitle", "title", "name")
			key := strings.ToLower(name)
			if name == "" || seen[key] {
				continue
			}
			seen[key] = true
			level := programLevel(firstText(item, "level"), name)
			duration := firstText(item, "duration")
			program := recommendProgram{
				Name:        name,
				Level:       level,
				Field:       programField(level, name),
				Duration:    duration,
				YearlyFee:   yearlyFee(firstText(item, "feesText", "fees", "fee"), duration),
				Eligibility: firstText(item, "eligibility"),
			}
			about := strings.Join([]string{name, firstText(item, "shift"), firstText(item, "focus")}, " ")
			for _, shift := range []string{"Morning", "Day", "Evening"} {
				if shiftPatterns[shift].MatchString(about) {
					program.Shifts = append(program.Shifts, shift)
				}
			}
			programs = append(programs, program)
		}
		if len(programs) > 0 {
			return programs
		}
	}
	return nil
}

// jsonItems reads a list of objects or names. Some rows hold the list as a JSON string.
func jsonItems(raw []byte) []map[string]any {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = []byte(text)
	}
	var values []any
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	items := make([]map[string]any, 0, len(values))
	for _, value := range values {
		switch v := value.(type) {
		case string:
			items = append(items, map[string]any{"name": v})
		case map[string]any:
			items = append(items, v)
		}
	}
	return items
}

func firstText(item map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := item[key].(type) {
		case string:
			if text := strings.TrimSpace(v); text != "" {
				return text
			}
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

// ---- Can the student join? ----

type entryStatus string

const (
	entryYes   entryStatus = "yes"
	entryCheck entryStatus = "check" // the college has to confirm it
	entryNo    entryStatus = "no"
)

var (
	bitCourse     = regexp.MustCompile(`(?i)^b\.?i\.?t\b|bachelor (of|in) information technology`)
	csitCourse    = regexp.MustCompile(`(?i)csit`)
	minimum18     = regexp.MustCompile(`(?i)^(bitm|bbs)\b`)
	biologyCourse = regexp.MustCompile(`(?i)microbio|biotech|nursing|pharm|\bmbbs\b|\bbds\b|health|medic`)
	microbiology  = regexp.MustCompile(`(?i)microbio`)
	physicsCourse = regexp.MustCompile(`(?i)physics`)
)

// programEntry applies the published entry rules. An unknown GPA or past study never rules a course out.
func programEntry(p recommendProgram, req CollegeRecommenderRequest) entryStatus {
	below := func(minimum float64) bool { return req.GPA > 0 && req.GPA < minimum }
	switch p.Level {
	case "+2":
		if below(1.6) {
			return entryNo
		}
		if p.Field == "sci" {
			if req.Before == "no" {
				return entryNo
			}
			if req.Before == "wait" || below(2) {
				return entryCheck
			}
		}
		return entryYes
	case "Bachelor":
		var need []string
		minimum := 0.0
		switch {
		case bitCourse.MatchString(p.Name):
			need, minimum = []string{"pcm", "mgm"}, 2
		case csitCourse.MatchString(p.Name), p.Field == "eng":
			need = []string{"pcm"}
		case minimum18.MatchString(p.Name):
			minimum = 1.8
		case p.Field == "sci" && biologyCourse.MatchString(p.Name):
			need = []string{"bio"}
		case p.Field == "sci":
			need = []string{"pcm", "bio"}
		}
		if below(minimum) {
			return entryNo
		}
		return subjectEntry(need, req.Before, below(1.8))
	case "Master":
		switch {
		case p.Field == "it":
			if below(2) {
				return entryNo
			}
			return subjectEntry([]string{"it"}, req.Before, false)
		case microbiology.MatchString(p.Name):
			return subjectEntry([]string{"micro"}, req.Before, false)
		case physicsCourse.MatchString(p.Name):
			return subjectEntry([]string{"phys"}, req.Before, false)
		case p.Field == "sci" || p.Field == "eng":
			return entryCheck // needs the same subject, which the questions do not name
		}
	}
	return entryYes
}

func subjectEntry(need []string, before string, check bool) entryStatus {
	if len(need) > 0 && before != "" && !slices.Contains(need, before) {
		if before != "alt" {
			return entryNo
		}
		check = true
	}
	if check {
		return entryCheck
	}
	return entryYes
}

// ---- Matching ----

var facilityPatterns = map[string]*regexp.Regexp{
	"library":  regexp.MustCompile(`(?i)library`),
	"computer": regexp.MustCompile(`(?i)computer|\bit lab|labs & technology`),
	"science":  regexp.MustCompile(`(?i)science|physics|chemistry|biology|laborator`),
	"wifi":     regexp.MustCompile(`(?i)wi-?\s?fi|internet`),
	"cafe":     regexp.MustCompile(`(?i)canteen|cafe|food`),
	"sports":   regexp.MustCompile(`(?i)\bsports?\b|futsal|basketball|playground|gym`),
	"bus":      regexp.MustCompile(`(?i)\bbus\b|transport`),
	"hall":     regexp.MustCompile(`(?i)auditorium|seminar|conference`),
	"clubs":    regexp.MustCompile(`(?i)club|extra.?curricular|\beca\b`),
	"hostel":   regexp.MustCompile(`(?i)hostel|accommodation|dormitor`),
	"counsel":  regexp.MustCompile(`(?i)counsel`),
}

var facilityNames = map[string]string{
	"library": "library", "computer": "computer lab", "science": "science lab", "wifi": "Wi-Fi", "cafe": "canteen",
	"sports": "sports", "bus": "college bus", "hall": "seminar hall", "clubs": "clubs",
}

// goalPriority adds what matters for the student's goal to what they picked.
var goalPriority = map[string]string{
	"job": "career", "biz": "career", "gov": "results", "study": "teach", "abroad": "results",
	"eng": "teach", "med": "teach", "law": "teach",
}

// suggestedField names the field for a student who is not sure: what they enjoy
// first, then their goal and past study. ok reports whether the course can be joined.
func suggestedField(req CollegeRecommenderRequest) (likes, goal string) {
	likes = map[string]string{"tech": "it", "build": "eng", "money": "mgmt", "sci": "sci", "law": "law", "people": "hum"}[req.Like]
	switch req.Level {
	case "+2":
		if likes == "it" || likes == "eng" {
			likes = "sci"
		}
		goal = map[string]string{"eng": "sci", "med": "sci", "biz": "mgmt", "law": "law"}[req.Goal]
	case "Master":
		if likes == "eng" {
			likes = "it"
		} else if likes == "law" {
			likes = "hum"
		}
		goal = map[string]string{"mgmt": "mgmt", "it": "it", "micro": "sci", "phys": "sci", "hum": "hum"}[req.Before]
	default:
		switch req.Goal {
		case "biz":
			goal = "mgmt"
		case "gov":
			goal = "law"
		default:
			goal = map[string]string{"pcm": "it", "bio": "sci", "mgm": "it", "mg": "mgmt", "other": "hum"}[req.Before]
		}
	}
	return likes, goal
}

// fieldClosed reports that past study shuts every course of a field.
func fieldClosed(field string, req CollegeRecommenderRequest) bool {
	sample := map[string]string{
		"+2sci": "Science", "Bacheloreng": "BE Civil", "Bachelorsci": "BSc Physics",
		"Masterit": "MIT", "Mastersci": "MSc Physics",
	}[req.Level+field]
	if sample == "" {
		return false
	}
	if req.Level == "Master" && field == "sci" && req.Before == "micro" {
		return false
	}
	return programEntry(recommendProgram{Name: sample, Level: req.Level, Field: field}, req) == entryNo
}

func matchCollege(c recommendCandidate, req CollegeRecommenderRequest) (CollegeRecommendationResult, bool) {
	wantField := req.Field
	if wantField == "any" {
		wantField = ""
	}
	suited, reason := "", ""
	if wantField == "" {
		likes, goal := suggestedField(req)
		if likes != "" && !fieldClosed(likes, req) {
			suited, reason = likes, " suits what you enjoy"
		} else if goal != "" && !fieldClosed(goal, req) {
			suited, reason = goal, " suits your goal and past study"
		}
	}

	wantShifts := []string{}
	if req.Shift != "" && req.Shift != "any" {
		wantShifts = append(wantShifts, req.Shift)
	} else if req.Work == "yes" {
		wantShifts = append(wantShifts, "Morning", "Evening")
	}
	shiftFits := func(p recommendProgram) bool {
		return slices.ContainsFunc(p.Shifts, func(s string) bool { return slices.Contains(wantShifts, s) })
	}

	// The best course is one the student can surely join, then one that suits them, then the cheapest.
	type option struct {
		recommendProgram
		status entryStatus
	}
	var courses []CollegeRecommendationCourse
	var open []option
	for _, p := range c.Programs {
		if p.Level != req.Level {
			continue
		}
		status := programEntry(p, req)
		courses = append(courses, CollegeRecommendationCourse{Name: p.Name, CanApply: string(status)})
		if status != entryNo && (wantField == "" || p.Field == wantField) {
			open = append(open, option{p, status})
		}
	}
	if len(open) == 0 {
		return CollegeRecommendationResult{}, false
	}
	rank := func(o option) int {
		score := 0
		if o.status == entryYes {
			score += 8
		}
		if suited != "" && o.Field == suited {
			score += 4
		}
		if shiftFits(o.recommendProgram) {
			score += 2
		}
		if o.YearlyFee > 0 {
			score++
		}
		return score
	}
	sort.SliceStable(open, func(i, j int) bool {
		if a, b := rank(open[i]), rank(open[j]); a != b {
			return a > b
		}
		return open[i].YearlyFee < open[j].YearlyFee
	})
	best := open[0]

	reasons := []CollegeRecommendationReason{}
	say := func(ok bool, text string) {
		reasons = append(reasons, CollegeRecommendationReason{OK: ok, Text: text})
	}
	has := func(facility string) bool {
		return slices.ContainsFunc(c.Facilities, facilityPatterns[facility].MatchString)
	}

	// Course
	inField := suited == "" || best.Field == suited
	course := 100
	if best.status == entryYes {
		say(true, "You can apply for "+best.Name)
	} else {
		course = 65
		if best.Eligibility != "" {
			say(false, "Entry rule for "+best.Name+": "+best.Eligibility)
		} else {
			say(false, "Check the entry rule for "+best.Name+" with the college")
		}
	}
	if !inField {
		course -= 40
	}

	// Fees
	var fees *int
	if best.YearlyFee > 0 {
		over := best.YearlyFee - req.Budget
		if req.Budget >= noBudgetLimit || over <= 0 {
			fees = new(100)
			say(true, best.Name+" costs about "+rupees(best.YearlyFee)+" a year")
		} else {
			fees = new(max(0, int(math.Round(100-float64(over)/float64(req.Budget)*160))))
			say(false, best.Name+" costs "+rupees(over)+" a year over your budget")
		}
	} else {
		say(false, "The fee for "+best.Name+" is not listed")
	}

	// Place
	place := scorePlace(c, req, has, say)

	if len(open) > 1 {
		names := []string{}
		for _, o := range open[1:min(len(open), 4)] {
			names = append(names, o.Name)
		}
		text := "Also teaches " + strings.Join(names, ", ")
		if more := len(open) - 4; more > 0 {
			text += fmt.Sprintf(" and %d more", more)
		}
		say(true, text)
	}

	// Quality
	quality := scoreQuality(c, req, best.YearlyFee, has)
	if quality == nil && len(req.Care) > 0 {
		say(false, "No student ratings yet for what you care about")
	}

	// Type
	kind := []int{100, 100, 100}
	if len(wantShifts) > 0 {
		switch {
		case len(best.Shifts) == 0:
			kind[0] = unknownScore
			say(false, "Class time is not listed, ask the college")
		case shiftFits(best.recommendProgram):
			text := best.Name + " runs in the " + strings.ToLower(strings.Join(best.Shifts, " and "))
			if req.Work == "yes" {
				text += ", so you can work"
			}
			say(true, text)
		default:
			kind[0] = 20
			say(false, best.Name+" runs in the "+strings.ToLower(strings.Join(best.Shifts, " and ")))
		}
	}
	if req.Type == "private" || req.Type == "public" {
		private := strings.Contains(c.Type, "Private") || strings.Contains(c.Type, "Foreign")
		switch {
		case c.Type == "":
			kind[1] = unknownScore
			say(false, "College type is not listed")
		case private != (req.Type == "private"):
			kind[1] = 20
			if private {
				say(false, "It is a private college")
			} else {
				say(false, "Not a private college")
			}
		}
	}
	if req.Level != "+2" && req.University != "" && req.University != "any" {
		switch {
		case c.Affiliation == "":
			kind[2] = unknownScore
			say(false, "University is not listed")
		case strings.Contains(universityKey(c.Affiliation), universityKey(req.University)):
			say(true, c.Affiliation+" degree")
		default:
			kind[2] = 20
			say(false, c.Affiliation+" degree, not the university you chose")
		}
	}

	if suited != "" {
		if inField {
			say(true, best.Name+reason)
		} else {
			say(false, "No course here in the field that suits you")
		}
	}

	// Campus
	campus := new(100)
	if len(req.Must) > 0 {
		if len(c.Facilities) == 0 {
			campus = nil
			say(false, "Facilities are not listed yet")
		} else {
			missing := []string{}
			for _, facility := range req.Must {
				if !has(facility) {
					missing = append(missing, facilityNames[facility])
				}
			}
			campus = new(int(math.Round(float64(len(req.Must)-len(missing)) / float64(len(req.Must)) * 100)))
			if len(missing) > 0 {
				say(false, "Not listed: "+strings.Join(missing, ", "))
			}
		}
	}

	if req.Aid == "yes" {
		if c.Scholarships > 0 {
			say(true, "Offers scholarships")
		} else {
			say(false, "No scholarship listed")
		}
	}

	breakdown := CollegeRecommendationBreakdown{
		Course: course, Fees: fees, Place: place, Quality: quality,
		Type: int(math.Round(float64(kind[0]+kind[1]+kind[2]) / 3)), Campus: campus,
	}
	score := overallMatch(breakdown)
	if !inField {
		// A college without the field that suits them is never the best fit.
		if req.Like != "" {
			score = min(score-10, 64)
		} else {
			score = min(score, 84)
		}
	}

	return CollegeRecommendationResult{
		ID: c.ID, InstitutionID: c.InstitutionID, Name: c.Name, Location: c.Location, Type: c.Type,
		Logo: c.Logo, Verified: c.Verified, Affiliation: c.Affiliation, Rating: c.Rating, Reviews: c.Reviews,
		Course: best.Name, YearlyFee: best.YearlyFee, Duration: best.Duration, ClassTime: strings.Join(best.Shifts, ", "),
		CanApply: string(best.status), Hostel: has("hostel"), Courses: courses,
		MatchScore: max(score, 0), Reasons: reasons, Breakdown: breakdown,
	}, true
}

func overallMatch(b CollegeRecommendationBreakdown) int {
	known := func(part *int) int {
		if part == nil {
			return unknownScore
		}
		return *part
	}
	w := recommendWeights
	total := b.Course*w.Course + known(b.Fees)*w.Fees + known(b.Place)*w.Place +
		known(b.Quality)*w.Quality + b.Type*w.Type + known(b.Campus)*w.Campus
	return int(math.Round(float64(total) / 100))
}

var valley = []string{"Kathmandu", "Lalitpur", "Bhaktapur"}

// scorePlace compares districts. shortcut: travel time is judged from the two
// districts, not a route; use the colleges' map points if students need minutes.
func scorePlace(c recommendCandidate, req CollegeRecommenderRequest, has func(string) bool, say func(bool, string)) *int {
	wantProvince := strings.TrimSuffix(req.Province, " Province")
	anywhere := wantProvince == "" || wantProvince == "any"
	district, province := districtOf(c.Location)
	if province == "" {
		province = strings.TrimSuffix(c.Province, " Province")
	}
	if province == "" && !anywhere {
		say(false, "Location is not listed")
		return nil
	}

	near := 100
	where := "In " + c.Location
	far := false
	switch {
	case anywhere:
	case province != wantProvince:
		near = 10
		where += ", not " + wantProvince + " Province"
	case req.District != "" && district != req.District:
		near = 65
		where += ", not " + req.District
		far = req.Stay == "home" && req.Trip != ""
	case req.District != "":
		where += ", as you asked"
	}
	inValley := slices.Contains(valley, req.District) && slices.Contains(valley, district)
	if far {
		times := map[string]int{"30": 20, "60": 40, "any": 65}
		if inValley {
			times = map[string]int{"30": 50, "60": 90, "any": 100}
		}
		near = times[req.Trip]
	}
	if c.Location != "" {
		say(near == 100, where)
	}
	if far && req.Trip != "any" {
		if inValley && req.Trip == "60" {
			say(true, "Inside the valley, so check your route")
		} else {
			say(false, "Travel may take longer than you want")
		}
	}

	switch req.Stay {
	case "hostel":
		if has("hostel") {
			say(true, "Has a hostel")
		} else {
			near = near * 6 / 10
			say(false, "No hostel listed")
		}
	case "home":
		if has("bus") {
			say(true, "Has a college bus")
		} else {
			near = near * 9 / 10
			say(false, "No college bus listed")
		}
	}
	return &near
}

// scoreQuality averages what is known about the things the student cares about.
// Student reviews come first; the institution's own answers count for less.
func scoreQuality(c recommendCandidate, req CollegeRecommenderRequest, fee int, has func(string) bool) *int {
	keys := slices.Clone(req.Care)
	if goal := goalPriority[req.Goal]; goal != "" && !slices.Contains(keys, goal) {
		keys = append(keys, goal)
	}
	claims := func(answers ...string) float64 {
		if slices.ContainsFunc(answers, func(answer string) bool { return strings.Contains(c.Claims, `"`+answer) }) {
			return 0.8
		}
		return 0
	}
	rated := func(category string, answers ...string) float64 {
		if rating := c.Ratings[category]; rating > 0 {
			return rating / 5
		}
		return claims(answers...)
	}
	share := func(facilities ...string) float64 {
		if len(c.Facilities) == 0 {
			return 0
		}
		found := 1.0
		for _, facility := range facilities {
			if has(facility) {
				found++
			}
		}
		return found / float64(len(facilities)+1)
	}

	total, count := 0.0, 0
	for _, key := range keys {
		value := 0.0 // 0 means unknown
		switch key {
		case "teach":
			value = rated("Teaching Quality & Faculty Support", "Academic Excellence")
		case "results":
			value = claims("Academic Excellence")
		case "career":
			value = rated("Placement & Internships", "Career & Industry Focused")
		case "cost":
			if fee > 0 {
				value = max(0.2, 1-float64(fee)/noBudgetLimit)
			}
		case "name":
			if value = c.Rating / 5; value == 0 {
				value = claims("Highly Reputed")
			}
		case "labs":
			if value = rated("Infrastructure & Lab Facilities"); value == 0 {
				value = share("library", "science", "computer")
			}
		case "support":
			if has("counsel") {
				value = 0.95
			}
		case "campus":
			if value = rated("Social & Campus Life", "Vibrant Campus Life", "Highly Active"); value == 0 {
				value = share("sports", "clubs")
			}
		}
		if value > 0 {
			total += value
			count++
		}
	}
	if count == 0 {
		return nil
	}
	return new(int(math.Round(total / float64(count) * 100)))
}

// universityKey keeps the letters, so "Far-Western" and "Far Western" agree.
// The w is for "Tribhuwan", a spelling colleges also use.
func universityKey(name string) string {
	return strings.Map(func(r rune) rune {
		if r == 'w' {
			return 'v'
		}
		if r < 'a' || r > 'z' {
			return -1
		}
		return r
	}, strings.ToLower(name))
}

var provinceDistricts = map[string]string{
	"Koshi":         "Bhojpur,Dhankuta,Ilam,Jhapa,Khotang,Morang,Okhaldhunga,Panchthar,Sankhuwasabha,Solukhumbu,Sunsari,Taplejung,Terhathum,Udayapur",
	"Madhesh":       "Bara,Dhanusha,Mahottari,Parsa,Rautahat,Saptari,Sarlahi,Siraha",
	"Bagmati":       "Bhaktapur,Chitwan,Dhading,Dolakha,Kathmandu,Kavrepalanchok,Lalitpur,Makwanpur,Nuwakot,Ramechhap,Rasuwa,Sindhuli,Sindhupalchok",
	"Gandaki":       "Baglung,Gorkha,Kaski,Lamjung,Manang,Mustang,Myagdi,Nawalpur,Parbat,Syangja,Tanahun",
	"Lumbini":       "Arghakhanchi,Banke,Bardiya,Dang,Gulmi,Kapilvastu,Palpa,Parasi,Pyuthan,Rolpa,Rukum Purba,Rupandehi",
	"Karnali":       "Dailekh,Dolpa,Humla,Jajarkot,Jumla,Kalikot,Mugu,Rukum Paschim,Salyan,Surkhet",
	"Sudurpashchim": "Achham,Baitadi,Bajhang,Bajura,Dadeldhura,Darchula,Doti,Kailali,Kanchanpur",
}

// Colleges often give their city instead of the district.
var cityDistricts = map[string]string{
	"Pokhara": "Kaski", "Biratnagar": "Morang", "Dharan": "Sunsari", "Itahari": "Sunsari", "Birtamod": "Jhapa",
	"Janakpur": "Dhanusha", "Birgunj": "Parsa", "Bharatpur": "Chitwan", "Hetauda": "Makwanpur", "Kirtipur": "Kathmandu",
	"Butwal": "Rupandehi", "Bhairahawa": "Rupandehi", "Nepalgunj": "Banke", "Dhangadhi": "Kailali", "Patan": "Lalitpur",
	"Banepa": "Kavrepalanchok", "Dhulikhel": "Kavrepalanchok", "Kavre": "Kavrepalanchok", "Birendranagar": "Surkhet",
}

func districtOf(location string) (district, province string) {
	words := " " + strings.Join(strings.FieldsFunc(strings.ToLower(location), func(r rune) bool { return r < 'a' || r > 'z' }), " ") + " "
	named := func(place string) bool { return strings.Contains(words, " "+strings.ToLower(place)+" ") }
	for name, districts := range provinceDistricts {
		for _, d := range strings.Split(districts, ",") {
			if named(d) {
				return d, name
			}
		}
	}
	for city, d := range cityDistricts {
		if named(city) {
			return districtOf(d)
		}
	}
	for name := range provinceDistricts {
		if named(name) {
			return "", name
		}
	}
	return "", ""
}

// rupees writes an amount with Nepali digit groups: Rs 2,80,000.
func rupees(amount int) string {
	digits := strconv.Itoa(amount)
	if len(digits) <= 3 {
		return "Rs " + digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	for len(head) > 2 {
		tail = head[len(head)-2:] + "," + tail
		head = head[:len(head)-2]
	}
	return "Rs " + head + "," + tail
}

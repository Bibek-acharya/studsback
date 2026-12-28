package scholarship

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// recommendWeights are the parts of the overall match, in percent.
var recommendWeights = struct{ Course, Marks, Studies, About, Ready, Time int }{25, 20, 15, 15, 15, 10}

// nepalToday is the date in Nepal as deadlines are stored: midnight UTC.
func nepalToday(now time.Time) time.Time {
	return now.UTC().Add(5*time.Hour + 45*time.Minute).Truncate(24 * time.Hour)
}

func (s *Service) RecommendScholarships(req ScholarshipRecommendRequest) ([]RecommendResult, error) {
	scholarships, err := s.repo.FindAllForRecommendation()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	results := make([]RecommendResult, 0, len(scholarships))
	for _, scholarship := range scholarships {
		if result, ok := matchScholarship(scholarship, req, now); ok {
			results = append(results, result)
		}
	}
	// The query already puts the nearest deadline first.
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Fits != results[j].Fits {
			return results[i].Fits
		}
		return results[i].Score > results[j].Score
	})
	return results, nil
}

// ---- Reading a scholarship's rules ----
//
// Providers write their rules as free text, so these read the usual wordings.
// shortcut: a rule worded another way is not judged, only listed in the details;
// give the provider form its own fields for these rules when that costs matches.

var (
	blockTag    = regexp.MustCompile(`(?i)</(p|li|h[1-6]|div)>|<br\s*/?>`)
	anyTag      = regexp.MustCompile(`<[^>]*>`)
	spaces      = regexp.MustCompile(`[ \t]+`)
	emptyLines  = regexp.MustCompile(`\s*\n\s*`)
	embassyName = regexp.MustCompile(`(?i)embassy of \w+`)
)

// plainText keeps the line breaks of rich text and drops the rest of its markup.
func plainText(value string) string {
	value = anyTag.ReplaceAllString(blockTag.ReplaceAllString(value, "\n"), " ")
	value = strings.ReplaceAll(html.UnescapeString(value), "\u00a0", " ")
	return strings.TrimSpace(emptyLines.ReplaceAllString(spaces.ReplaceAllString(value, " "), "\n"))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

type textRule struct {
	key   string
	match *regexp.Regexp
}

var levelRules = []textRule{
	{"+2", regexp.MustCompile(`(?i)\+\s?2|plus two|higher secondary|\b(class|grade) ?1[12]\b`)},
	{"Bachelor", regexp.MustCompile(`(?i)bachelor|under\s?-?graduate`)},
	{"Master", regexp.MustCompile(`(?i)\bmasters?\b|post\s?-?graduate|\bm\.?\s?phil\b|\bph\.?\s?d\b|doctora`)},
}

var everyLevel = regexp.MustCompile(`(?i)\b(all|any) levels?\b`)

func scholarshipLevels(s Scholarship) []string {
	text := strings.Join(append(parseStringArray(s.FieldOfStudy), s.EducationLevel, s.EducationLevelOther, s.DegreeLevel), " | ")
	if firstNonEmpty(s.EducationLevel, s.EducationLevelOther, s.DegreeLevel) == "" {
		text += " | " + s.Title
	}
	var levels []string
	for _, rule := range levelRules {
		if rule.match.MatchString(text) || everyLevel.MatchString(text) {
			levels = append(levels, rule.key)
		}
	}
	return levels
}

// Each rule takes its words out of the text, so "Computer Science" is not also Science.
var courseRules = []textRule{
	{"it", regexp.MustCompile(`(?i:\b(bit|bitm|bim|bca|mit|mca|csit|ict)\b|\bcomput(er|ing)( science| applications?)?|information (technology|systems?|management)|software|data science|artificial intelligence|cyber ?security)|\bIT\b`)},
	{"health", regexp.MustCompile(`(?i)\b(mbbs|bds|bph|mph)\b|\bmedic\w*( science\w*| laborator\w*| technolog\w*)*|\bnurs\w*|pharm\w*|\bdent\w*|health( science\w*)?|nutrition|diet\w*|ayurved\w*|physiotherap\w*`)},
	{"eng", regexp.MustCompile(`(?i)engineering|architect\w*|\b[bm]\.?\s?tech\b`)},
	{"law", regexp.MustCompile(`(?i)(\bb\.?a\.?,?\s*)?\bll\.?\s?[bm]\b|\blaws?\b|\blegal\b`)},
	{"media", regexp.MustCompile(`(?i)journalis\w*|mass communication|\bmedia\b`)},
	{"edu", regexp.MustCompile(`(?i)education|\b[bm]\.?\s?ed\b|\bteach\w*|examination\w*`)},
	{"hum", regexp.MustCompile(`(?i)humanit\w*|\barts?\b|social( scien\w*| work\w*)?|sociolog\w*|political scien\w*|psycholog\w*|\blabour\b|development stud\w*|rural development|international relations|design|music|\blanguages?\b|\benglish\b|linguist\w*|history`)},
	{"mgmt", regexp.MustCompile(`(?i)\b(bba|bbs|bbm|bhm|mba|mbs|mbm)\b|management( scien\w*)?|business|commerce|financ\w*|\baccount\w*|economics|hotel|hospitality|tourism|marketing|\bbank\w*|entrepreneur\w*`)},
	{"sci", regexp.MustCompile(`(?i)scien\w*|\b[bm]\.?\s?sc\b|agricultur\w*|forest\w*|zoolog\w*|botan\w*|\w*biolog\w*|physics|chemi\w*|mathemat\w*|statistic\w*|environment\w*|wildlife|veterinar\w*|technolog\w*|geolog\w*|\bstem\b`)},
}

var everyCourse = regexp.MustCompile(`(?i)\b(all|any)\b.*\b(subjects?|fields?|courses?|streams?|programs?|facult|disciplines?)|^\s*(all|any|open|general)\s*$|school education`)

// scholarshipCourses gives the course groups; open means every course counts.
func scholarshipCourses(fields []string) (courses []string, open bool) {
	open = true
	for _, field := range fields {
		if everyCourse.MatchString(field) {
			return nil, true
		}
		for _, rule := range courseRules {
			if rule.match.MatchString(field) {
				field = rule.match.ReplaceAllString(field, " ")
				if !slices.Contains(courses, rule.key) {
					courses = append(courses, rule.key)
				}
			}
		}
		open = false
	}
	return courses, open
}

var courseNames = map[string]string{
	"it": "IT and Computing", "eng": "Engineering", "mgmt": "Management", "health": "Medicine and Health", "sci": "Science",
	"law": "Law", "media": "Journalism", "edu": "Education", "hum": "Humanities and Design",
	"+2hum": "Humanities", "Masterhum": "Social sciences",
}

// wideCourses are the groups an answer also stands for, where the question offers fewer choices.
var wideCourses = map[string][]string{
	"+2sci": {"it", "eng", "health"}, "+2hum": {"edu", "media"}, "Bachelorhum": {"edu"}, "Mastersci": {"health"}, "Masterhum": {"media"},
}

var countryRules = []textRule{
	{"India", regexp.MustCompile(`(?i)\bindia\b`)},
	{"China", regexp.MustCompile(`(?i)\bchin(a|ese)\b`)},
	{"Japan", regexp.MustCompile(`(?i)\bjapan(ese)?\b|\bMEXT\b`)},
	{"South Korea", regexp.MustCompile(`(?i)\bkorean?\b`)},
	{"Bangladesh", regexp.MustCompile(`(?i)\bbangladesh\b`)},
	{"Türkiye", regexp.MustCompile(`(?i)t[uü]rk(ey|iye)`)},
	{"USA", regexp.MustCompile(`\bU\.?S\.?A?\b|(?i:united states|\bamerican?\b|fulbright)`)},
	{"UK", regexp.MustCompile(`\bU\.?K\b|(?i:united kingdom|england|scotland|chevening)`)},
	{"Australia", regexp.MustCompile(`(?i)\baustralian?\b`)},
	{"Germany", regexp.MustCompile(`(?i)\bgerman(y)?\b|\bDAAD\b`)},
	{"Europe", regexp.MustCompile(`(?i)\beurope(an)?\b|erasmus|france|\bitaly\b|netherlands|sweden|norway|denmark|finland|switzerland|belgium|austria|hungary|poland|\bspain\b`)},
	{"Abroad", regexp.MustCompile(`(?i)\babroad\b|overseas|canada|new zealand|thailand|malaysia|singapore|sri lanka|pakistan|russia|israel|qatar|\buae\b`)},
}

// scholarshipCountry is where the student will study. The location is often only the provider's office.
func scholarshipCountry(s Scholarship) string {
	text := embassyName.ReplaceAllString(strings.Join([]string{s.CoverageArea, s.Title, s.Location}, " | "), " ")
	for _, rule := range countryRules {
		if rule.match.MatchString(text) {
			return rule.key
		}
	}
	return "Nepal"
}

var groupRules = []textRule{
	{"women", regexp.MustCompile(`(?i)\bwom[ae]n\b|\bfemales?\b|\bgirls?\b`)},
	{"dalit", regexp.MustCompile(`(?i)\bdalits?\b`)},
	{"janajati", regexp.MustCompile(`(?i)janajati|indigenous`)},
	{"madhesi", regexp.MustCompile(`(?i)\bmadhesi\b`)},
	{"muslim", regexp.MustCompile(`(?i)\bmuslims?\b`)},
	{"remote", regexp.MustCompile(`(?i)(remote|backward) (area|region|district)s?`)},
	{"disability", regexp.MustCompile(`(?i)disabilit|\bdisabled\b`)},
	{"martyr", regexp.MustCompile(`(?i)martyr|conflict[- ](victim|affected)`)},
}

var groupNames = map[string]string{
	"women": "women", "dalit": "Dalit", "janajati": "Janajati", "madhesi": "Madhesi", "muslim": "Muslim",
	"remote": "remote area", "disability": "disability", "martyr": "martyr family",
}

func groupsIn(text string) []string {
	var groups []string
	for _, rule := range groupRules {
		if rule.match.MatchString(text) {
			groups = append(groups, rule.key)
		}
	}
	return groups
}

func groupList(groups []string) string {
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = groupNames[group]
	}
	return strings.Join(names, ", ") + " students"
}

var (
	softRule       = regexp.MustCompile(`(?i)reserv|quota|priorit|prefer|encourag`)
	workerFamily   = regexp.MustCompile(`(?i)foreign employment|labour approval|migrant worker`)
	lowIncome      = regexp.MustCompile(`(?i)economically (poor|weak|backward|disadvantaged)|low[- ]income|financial(ly)? (need|weak|poor)|\bneedy\b|underprivileged|poor (famil|student)`)
	communitySch   = regexp.MustCompile(`(?i)(community|public|government)( or (community|public|government))? schools?`)
	anySchool      = regexp.MustCompile(`(?i)institutional|private|\bany school`)
	provinceName   = regexp.MustCompile(`(?i)\b(Koshi|Madhesh|Bagmati|Gandaki|Lumbini|Karnali|Sudurpas?h?chim) Province`)
	campusRule     = regexp.MustCompile(`\b(?:at|in|of) [A-Z][\w.' ]*(?:Campus|College|University)\b`)
	existingHolder = regexp.MustCompile(`(?i)only for students who already (receive|get|have)|already selected|not for new applicants`)
	renewalTitle   = regexp.MustCompile(`(?i)\brenewal\b`)

	firstYear = regexp.MustCompile(`(?i)\b(in|to|of) (the )?first (year|semester)\b|\bfirst[- ]year students|newly admitted|\b(class|grade) 11 students`)
	finalYear = regexp.MustCompile(`(?i)\bfinal[- ]year of\b|\bin (the |their )?final year\b|\b(class|grade) 12 students`)
	joined    = regexp.MustCompile(`(?i)\b(now|currently|already|presently) (studying|enrolled)|^studying (at|in)\b`)
	newEntry  = regexp.MustCompile(`(?i)new admission|\bnew students|\bentrance\b`)

	gpaRule     = regexp.MustCompile(`(?i)\bc?gpa\b\D{0,25}([1-4](?:\.\d+)?)\b|\b([1-4](?:\.\d+)?)\s*(?:c?gpa)\b`)
	percentRule = regexp.MustCompile(`(?i)(?:marks?|scored?|secured?|aggregate|obtained)\D{0,30}\b(\d{2})(?:\.\d+)?\s*(?:%|percent)|\b(\d{2})(?:\.\d+)?\s*(?:%|percent)\s*(?:marks?|or (?:above|more|higher)|in\b|aggregate)`)
	seeRule     = regexp.MustCompile(`(?i)\b(see|slc)\b`)
	ageRule     = regexp.MustCompile(`(?i)\b(?:under|below|less than|not (?:more|older) than|up to|maximum(?: age)?(?: of)?)\s+(?:the age of\s+)?(\d{2})\s*(?:years|$)`)
	workRule    = regexp.MustCompile(`(?i)\b(\d|two|three|five) years?.{0,25}\b(?:work|experience)`)
	gapRule     = regexp.MustCompile(`(?i)(?:complet|finish|graduat|pass)\w*\b.{0,40}\b(?:within|last|past)\D{0,15}(\d) years`)

	englishTest  = regexp.MustCompile(`(?i)ielts|toefl`)
	noEnglish    = regexp.MustCompile(`(?i)(no|without) (ielts|toefl)|(ielts|toefl)[^.]{0,30}not (required|needed)`)
	helpsLeaders = regexp.MustCompile(`(?i)leadership|volunteer|community service`)
)

var needRules = []textRule{
	{"entrance", regexp.MustCompile(`(?i)entrance|written (exam|test)`)},
	{"interview", regexp.MustCompile(`(?i)\binterviews?\b`)},
	{"essay", regexp.MustCompile(`(?i)\bessays?\b|study plan|proposal|motivation letter|(personal statement|statement of purpose)`)},
}

var needNames = map[string]string{
	"entrance": "an entrance exam", "interview": "an interview", "essay": "an essay or study plan", "english": "an English test score",
}

func needList(needs []string) string {
	names := make([]string, len(needs))
	for i, need := range needs {
		names[i] = needNames[need]
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// numberIn is the first number a rule captured, or 0.
func numberIn(rule *regexp.Regexp, text string) float64 {
	for i, value := range rule.FindStringSubmatch(text) {
		if i == 0 || value == "" {
			continue
		}
		if word, ok := map[string]float64{"two": 2, "three": 3, "five": 5}[strings.ToLower(value)]; ok {
			return word
		}
		number, _ := strconv.ParseFloat(value, 64)
		return number
	}
	return 0
}

// ruleLines are the entry rules, one per line.
func ruleLines(s Scholarship) []string {
	lines := parseStringArray(s.BasicEligibilityCriteria)
	for _, item := range parseDetailFieldArray(s.EligibilityCriteria) {
		lines = append(lines, strings.TrimPrefix(item.Title+": "+item.Description, ": "))
	}
	var rules []string
	for _, line := range lines {
		if line = strings.Trim(plainText(line), " :"); line != "" && !slices.Contains(rules, line) {
			rules = append(rules, line)
		}
	}
	return rules
}

func detailText(lists ...[]byte) string {
	var parts []string
	for _, list := range lists {
		for _, item := range parseDetailFieldArray(list) {
			parts = append(parts, item.Title, item.Name, item.Stage, item.Criterion, item.Criteria, item.Description)
		}
	}
	return plainText(strings.Join(parts, " | "))
}

// ---- Matching ----

// The youngest and oldest a student in each age answer can be.
var ageRanges = map[string][2]float64{"u21": {0, 20}, "u25": {21, 24}, "u30": {25, 29}, "u35": {30, 34}, "o35": {35, 99}}

// The fewest full years since the last degree.
var gapYears = map[string]float64{"g1": 0, "g4": 2, "g6": 5, "g7": 6.5}

// matchScholarship scores one scholarship. An answer the student did not give never rules one out.
// The second result is false when it is for another level or place.
func matchScholarship(s Scholarship, req ScholarshipRecommendRequest, now time.Time) (RecommendResult, bool) {
	levels := scholarshipLevels(s)
	if req.Level != "" && !slices.Contains(levels, req.Level) {
		return RecommendResult{}, false
	}
	country := scholarshipCountry(s)
	abroad := country != "Nepal"
	if abroad && (req.Level == "+2" || req.Study == "nepal") || !abroad && req.Level != "+2" && req.Study == "abroad" {
		return RecommendResult{}, false
	}
	if abroad && country != "Abroad" && len(req.Countries) > 0 && !slices.Contains(req.Countries, country) {
		return RecommendResult{}, false
	}

	rules := ruleLines(s)
	subtitle := plainText(s.EligibilitySubtitle)
	conditions := append(slices.Clone(rules), subtitle)
	conditionText := strings.Join(conditions, "\n")
	about := plainText(firstNonEmpty(s.Description, s.AboutParagraph1, s.ScholarshipDescription1))
	documents := parseStringArray(s.RequiredDocuments)

	blocked, reasons := []RecommendReason{}, []RecommendReason{}
	no := func(text string) { blocked = append(blocked, RecommendReason{Text: text}) }
	say := func(ok bool, text string) { reasons = append(reasons, RecommendReason{OK: ok, Text: text}) }

	// Course
	fields := parseStringArray(s.FieldOfStudy)
	courses, open := scholarshipCourses(fields)
	covers := strings.Join(fields[:min(len(fields), 4)], ", ")
	wanted := append([]string{req.Field}, wideCourses[req.Level+req.Field]...)
	course := 95
	switch {
	case open:
	case req.Field == "" || req.Field == "any":
		course = 70
		say(true, "Covers "+covers)
	case slices.ContainsFunc(wanted, func(key string) bool { return slices.Contains(courses, key) }):
		course = 100
		say(true, "Covers "+covers)
	case len(courses) == 0:
		course = unknownPart
		say(false, "Covers "+covers+", so check your course")
	default:
		course = 0
		name := courseNames[req.Level+req.Field]
		if name == "" {
			name = courseNames[req.Field]
		}
		no("It does not cover " + name + ".")
	}

	// Marks
	marks := 90
	for _, line := range conditions {
		// The student gives one GPA. A rule about an older exam cannot be compared with it.
		older := seeRule.MatchString(line) && req.Level != "+2"
		if need := numberIn(gpaRule, line); need > 0 && !older {
			switch {
			case req.GPA <= 0:
				marks = unknownPart
				say(false, fmt.Sprintf("It asks for GPA %.2f or above", need))
			case req.GPA < need:
				marks = 15
				no(fmt.Sprintf("It asks for GPA %.2f or above.", need))
			default:
				marks = 85
				if req.GPA >= need+0.4 {
					marks = 100
				}
				say(true, fmt.Sprintf("Your GPA of %.2f is enough", req.GPA))
			}
			break
		}
		if percent := numberIn(percentRule, line); percent >= 40 && !older {
			// 70% is a B+, or 3.2. Boards convert in different ways, so only a clear gap rules it out.
			need := min(percent/25+0.4, 4)
			switch {
			case req.GPA > 0 && req.GPA < need-0.6:
				marks = 15
				no(fmt.Sprintf("It asks for about %.0f%% marks.", percent))
			case req.GPA >= need:
				marks = 85
				if req.GPA >= need+0.4 {
					marks = 100
				}
				say(true, fmt.Sprintf("Your GPA of %.2f fits its %.0f%% rule", req.GPA, percent))
			default:
				marks = unknownPart
				say(false, fmt.Sprintf("Asks for about %.0f%%, so check your marksheet", percent))
			}
			break
		}
	}

	// Studies
	process := detailText(s.SelectionProcessSteps, s.SelectionProcess, s.SelectionRubricNew, s.SelectionRubric)
	level := map[string]string{"+2": "+2", "Master": "a Master"}[req.Level]
	first, final := "first-year", "final-year"
	if level == "" {
		level = "a Bachelor"
	} else if level == "+2" {
		first, final = "Class 11", "Class 12"
	}
	studies := 90
	if existingHolder.MatchString(conditionText+"\n"+plainText(s.ScholarshipSubtitle)) || renewalTitle.MatchString(s.Title) {
		studies = 0
		no("It is only for students who already receive it.")
	} else if req.Stage != "" {
		studies = 100
		switch {
		case firstYear.MatchString(conditionText):
			switch req.Stage {
			case "new":
				studies = 60
				say(false, "Apply after you join "+map[bool]string{true: "Class 11", false: "first year"}[level == "+2"])
			case "first":
				say(true, "You are a "+first+" student")
			default:
				no("It is only for " + first + " students.")
			}
		case finalYear.MatchString(conditionText):
			switch {
			case req.Stage != "later":
				no("It is only for " + final + " students.")
			case req.Level == "Bachelor":
				say(false, "Only for final-year students, so check your year")
			default:
				say(true, "You are a "+final+" student")
			}
		case slices.ContainsFunc(conditions, joined.MatchString):
			if req.Stage == "new" {
				no("You must already be studying " + level + ".")
			} else {
				say(true, "You are already studying "+level)
			}
		case newEntry.MatchString(strings.Join([]string{s.Title, s.ScholarshipType, conditionText, process, about}, "\n")):
			if req.Stage != "new" {
				no("It is only for students who have not joined yet.")
			}
		default:
			studies = 90
		}
	}

	// About you
	you, unsure := 85, false
	check := func(text string) {
		unsure = true
		say(false, text)
	}
	low := slices.ContainsFunc(append(slices.Clone(conditions), s.Title), func(line string) bool {
		return lowIncome.MatchString(line) && !softRule.MatchString(line)
	})
	only, reserved, openSeats := []string{}, []string{}, false
	types := parseDetailFieldArray(s.ScholarshipTypes)
	if len(types) == 0 {
		types = parseDetailFieldArray(s.ScholarshipTypesNew)
	}
	for _, seat := range types {
		groups := groupsIn(seat.Type + " " + seat.Name)
		reserved = append(reserved, groups...)
		openSeats = openSeats || len(groups) == 0
	}
	for _, line := range append(slices.Clone(conditions), s.Title) {
		if softRule.MatchString(line) {
			reserved = append(reserved, groupsIn(line)...)
		} else {
			only = append(only, groupsIn(line)...)
		}
	}
	if len(reserved) > 0 && !openSeats && len(types) > 0 {
		only = append(only, reserved...)
	}
	mine := func(groups []string) []string {
		var hits []string
		for _, group := range groups {
			if slices.Contains(req.Groups, group) && !slices.Contains(hits, group) {
				hits = append(hits, group)
			}
		}
		return hits
	}
	switch {
	case workerFamily.MatchString(conditionText + "\n" + s.Title):
		if slices.Contains(req.Groups, "migrant") {
			you = 100
			say(true, "It is for children of affected foreign workers")
		} else {
			you = 20
			no("It is for children of affected foreign workers.")
		}
	case len(only) > 0:
		slices.Sort(only)
		only = slices.Compact(only)
		switch {
		case len(mine(only)) > 0:
			you = 100
			say(true, "You are in a group it supports")
		case low && req.Income == "low":
			you = 100
			say(true, "It supports low-income families")
		case req.Income == "":
			check("It is only for " + groupList(only))
		case low:
			you = 20
			no("It is for listed groups or low-income families.")
		default:
			you = 20
			no("It is only for " + groupList(only) + ".")
		}
	case low:
		switch req.Income {
		case "low":
			you = 100
			say(true, "Your family income fits")
		case "high":
			you = 20
			no("Your family income is above its limit.")
		default:
			check("It is for low-income families, so check its income limit")
		}
	case len(reserved) > 0:
		you = 75
		if hits := mine(reserved); len(hits) > 0 {
			you = 100
			say(true, "Has reserved seats for "+groupList(hits))
		}
	}

	for _, line := range conditions {
		if !communitySch.MatchString(line) || anySchool.MatchString(line) || req.School == "" {
			continue
		}
		if softRule.MatchString(line) {
			if req.School == "public" {
				say(true, "Community school students can get a reserved seat or priority")
			}
		} else if req.School == "public" {
			you = 100
			say(true, "You went to a community school")
		} else {
			no("It is only for community school students.")
		}
		break
	}

	if req.Province != "" {
		home := strings.TrimSuffix(req.Province, " Province")
		var provinces []string
		for _, found := range provinceName.FindAllStringSubmatch(s.CoverageArea+"\n"+conditionText, -1) {
			provinces = append(provinces, provinceKey(found[1]))
		}
		excluded := slices.ContainsFunc(parseStringArray(s.ExcludedRegions), func(region string) bool {
			return provinceKey(strings.TrimSuffix(region, " Province")) == provinceKey(home)
		})
		switch {
		case excluded:
			no("It does not cover " + home + " Province.")
		case len(provinces) == 1 && provinces[0] != provinceKey(home):
			no("It is only for " + provinceName.FindStringSubmatch(s.CoverageArea + "\n" + conditionText)[1] + " Province.")
		case len(provinces) > 0 && !slices.Contains(provinces, provinceKey(home)):
			no("It does not cover " + home + " Province.")
		case len(provinces) > 0:
			you = 100
			say(true, "You live in "+home+" Province")
		}
	}

	for _, line := range conditions {
		if limit := numberIn(ageRule, line); limit > 0 {
			rule := fmt.Sprintf("You must be under %.0f", limit)
			switch ages, known := ageRanges[req.Age]; {
			case known && ages[0] >= limit:
				no(rule + ".")
			case known && ages[1] < limit:
				say(true, fmt.Sprintf("You are under %.0f", limit))
			default:
				check(rule)
			}
			break
		}
	}
	if req.Level == "Master" {
		if years := numberIn(workRule, conditionText); years > 0 && req.Work != "" {
			if done, _ := strconv.ParseFloat(req.Work, 64); done >= years {
				say(true, fmt.Sprintf("You have the %.0f years of work it asks for", years))
			} else {
				no(fmt.Sprintf("It asks for %.0f years of full-time work.", years))
			}
		}
		if years := numberIn(gapRule, conditionText); years > 0 && req.Gap != "" {
			if gapYears[req.Gap] > years {
				no(fmt.Sprintf("Your last degree should be %.0f years old or less.", years))
			} else {
				say(true, "You finished your degree recently enough")
			}
		}
	}
	for _, line := range rules {
		if campusRule.MatchString(line) {
			check(line)
			break
		}
	}
	if abroad && req.Passport != "" {
		if req.Passport == "yes" {
			say(true, "You have a passport")
		} else {
			you -= 15
			say(false, "You need a passport first")
		}
	}
	if unsure {
		you -= 25
	}

	// Ready
	needs, ready, missing := []string{}, []string{}, []string{}
	asked := strings.Join(append([]string{s.Title, s.ScholarshipType, process, conditionText}, documents...), "\n")
	for _, rule := range needRules {
		text := asked
		if rule.key == "entrance" {
			text = strings.Join([]string{s.Title, s.ScholarshipType, process, conditionText}, "\n") // a past result can be a document
		}
		if rule.match.MatchString(text) {
			needs = append(needs, rule.key)
		}
	}
	if abroad && englishTest.MatchString(asked) && !noEnglish.MatchString(asked) {
		needs = append(needs, "english")
	}
	for _, need := range needs {
		if slices.Contains(req.Will, need) || need == "english" && (req.English == "have" || req.English == "can") {
			ready = append(ready, need)
		} else {
			missing = append(missing, need)
		}
	}
	readiness := 95
	if len(needs) > 0 {
		readiness = int(math.Round(30 + 70*float64(len(ready))/float64(len(needs))))
	}
	if len(req.Done) > 0 && helpsLeaders.MatchString(conditionText) {
		say(true, "Your leadership or volunteer work helps here")
	}
	if len(ready) > 0 {
		say(true, "You are ready for "+needList(ready))
	}
	if len(missing) > 0 {
		say(false, "Needs "+needList(missing))
	}

	// Time
	soon := 65
	var daysLeft *int
	if !s.Deadline.IsZero() {
		daysLeft = new(int(math.Ceil(s.Deadline.Sub(nepalToday(now)).Hours() / 24)))
		switch {
		case *daysLeft >= 14:
			soon = 100
		case *daysLeft >= 7:
			soon = 80
		default:
			soon = 55
		}
	}

	breakdown := RecommendResultBreakdown{
		Course: course, Marks: marks, Studies: studies, About: max(you, 20), Ready: readiness, Time: soon,
	}
	score := overallMatch(breakdown)
	if len(blocked) > 0 {
		score = min(int(math.Round(float64(score)*0.55)), 50)
	} else {
		score = max(score, 46)
	}

	award := firstNonEmpty(s.Value, s.FundingTypeOther, s.FundingType)
	if s.Value == "" && s.AmountPerStudent > 0 {
		award = fmt.Sprintf("Rs %.0f per student", s.AmountPerStudent)
	}
	return RecommendResult{
		ID: s.ID, Slug: scholarshipSlug(s), Title: s.Title, Provider: firstNonEmpty(s.ProviderName, s.Provider),
		Place: firstNonEmpty(s.CoverageArea, s.Location, country), Abroad: abroad, Award: award,
		Deadline: formatDeadline(s.Deadline), DaysLeft: daysLeft, DegreeLevel: firstNonEmpty(s.EducationLevelOther, s.DegreeLevel),
		FundingType: s.FundingType, ScholarshipType: s.ScholarshipType, Courses: fields, OpenToAll: open, Seats: s.TotalSeats,
		About: about, Rules: rules, Needs: needs, Documents: documents,
		Steps: parseDetailFieldArray(s.SelectionProcessSteps), Dates: parseDetailFieldArray(s.Timeline),
		ApplyLink: s.ApplyLink, Fits: len(blocked) == 0, Score: score,
		Reasons: append(blocked, reasons...), Breakdown: breakdown,
	}, true
}

// unknownPart stands in for a rule that has to be checked by hand.
const unknownPart = 50

// provinceKey makes the spellings of Sudurpashchim agree.
func provinceKey(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(key, "sudur") {
		return "sudurpashchim"
	}
	return key
}

func overallMatch(b RecommendResultBreakdown) int {
	w := recommendWeights
	total := b.Course*w.Course + b.Marks*w.Marks + b.Studies*w.Studies + b.About*w.About + b.Ready*w.Ready + b.Time*w.Time
	return int(math.Round(float64(total) / 100))
}

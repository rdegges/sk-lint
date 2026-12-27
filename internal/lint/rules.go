package lint

// Severity says whether a finding fails the run.
type Severity string

const (
	// SeverityError makes sk-lint exit 1.
	SeverityError Severity = "error"
	// SeverityWarning is advice. It never changes the exit code.
	SeverityWarning Severity = "warning"
)

const (
	specURL             = "https://agentskills.io/specification"
	specStructureURL    = specURL + "#directory-structure"
	specFrontmatterURL  = specURL + "#frontmatter"
	specNameURL         = specURL + "#name-field"
	specDescriptionURL  = specURL + "#description-field"
	specMetadataURL     = specURL + "#metadata-field"
	specBodyURL         = specURL + "#body-content"
	specDisclosureURL   = specURL + "#progressive-disclosure"
	specFileRefsURL     = specURL + "#file-references"
	claudeNamingURL     = "https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices#naming-conventions"
	claudeSkillScopeURL = "https://code.claude.com/docs/en/skills"
)

// Rule IDs are a public interface: people grep for them and store them in
// code scanning alerts. Never renumber or reuse one. Add new rules at the end
// of their group: SK0xx files, SK1xx frontmatter, SK2xx body, SK3xx several
// skills together.
const (
	RulePath             = "SK001"
	RuleMissingSkillFile = "SK002"
	RuleUnreadableFile   = "SK003"
	RuleFileTooLarge     = "SK004"

	RuleNoFrontmatter      = "SK101"
	RuleInvalidFrontmatter = "SK102"
	RuleDuplicateField     = "SK103"
	RuleUnknownField       = "SK104"
	RuleEmptyField         = "SK105"
	RuleFieldType          = "SK106"
	RuleNameFormat         = "SK107"
	RuleNameDirectory      = "SK108"
	RuleFieldLength        = "SK109"
	RuleMetadataValue      = "SK110"
	RuleVagueName          = "SK111"
	RuleTerseDescription   = "SK112"

	RuleBrokenLink  = "SK201"
	RuleMissingFile = "SK202"
	RuleBodyLength  = "SK203"

	RuleDuplicateSkill = "SK301"
)

// Rule describes one check. URL is the page that backs the rule; a finding
// about one field may link to that field's section instead.
type Rule struct {
	ID       string
	Name     string
	Severity Severity
	Summary  string
	URL      string
}

var rules = []Rule{
	{RulePath, "unreadable-path", SeverityError, "The path does not exist, cannot be read, or is not a skill", specStructureURL},
	{RuleMissingSkillFile, "missing-skill-file", SeverityError, "No SKILL.md was found, or its name has the wrong case", specStructureURL},
	{RuleUnreadableFile, "unreadable-skill-file", SeverityError, "SKILL.md is a broken link, is not a regular file, or cannot be read", specStructureURL},
	{RuleFileTooLarge, "skill-file-too-large", SeverityError, "SKILL.md is larger than 1 MiB", specDisclosureURL},

	{RuleNoFrontmatter, "missing-frontmatter", SeverityError, "The YAML frontmatter is missing or not closed", specFrontmatterURL},
	{RuleInvalidFrontmatter, "invalid-frontmatter", SeverityError, "The frontmatter is not one valid YAML mapping with string keys", specFrontmatterURL},
	{RuleDuplicateField, "duplicate-field", SeverityError, "A frontmatter key appears more than once", specFrontmatterURL},
	{RuleUnknownField, "unknown-field", SeverityError, "A frontmatter key is not in the Agent Skills spec", specFrontmatterURL},
	{RuleEmptyField, "empty-field", SeverityError, "`name` or `description` is missing, or a field is blank", specFrontmatterURL},
	{RuleFieldType, "field-type", SeverityError, "A field that must be a string has another YAML type", specFrontmatterURL},
	{RuleNameFormat, "name-format", SeverityError, "`name` is not 1-64 lowercase letters, digits, and single hyphens", specNameURL},
	{RuleNameDirectory, "name-directory-mismatch", SeverityError, "`name` does not match the skill's directory name", specNameURL},
	{RuleFieldLength, "field-length", SeverityError, "`description` or `compatibility` is too long", specFrontmatterURL},
	{RuleMetadataValue, "metadata-value", SeverityError, "`metadata` is not a map of strings to strings", specMetadataURL},
	{RuleVagueName, "vague-name", SeverityWarning, "`name` is a generic word such as `helper` or `utils`", claudeNamingURL},
	{RuleTerseDescription, "terse-description", SeverityWarning, "`description` is too short to say what the skill does and when to use it", specDescriptionURL},

	{RuleBrokenLink, "broken-link", SeverityWarning, "A relative Markdown link points at a file that does not exist", specFileRefsURL},
	{RuleMissingFile, "missing-file-reference", SeverityWarning, "The body mentions a `scripts/`, `references/`, or `assets/` file that does not exist", specFileRefsURL},
	{RuleBodyLength, "body-too-long", SeverityWarning, "The body is longer than 500 lines", specDisclosureURL},

	{RuleDuplicateSkill, "duplicate-skill-name", SeverityWarning, "Two skills found in one scan have the same name", claudeSkillScopeURL},
}

// Rules returns every rule in ID order.
func Rules() []Rule {
	return append([]Rule(nil), rules...)
}

func ruleByID(id string) Rule {
	for _, r := range rules {
		if r.ID == id {
			return r
		}
	}
	panic("unknown lint rule " + id)
}

// fieldURL links to the spec section for one frontmatter field.
func fieldURL(field string) string {
	if _, ok := allowedFields[field]; ok {
		return specURL + "#" + field + "-field"
	}
	return ""
}

// finding is a problem inside one SKILL.md before the path is known. A zero
// line means the finding is about the whole file.
type finding struct {
	rule  string
	field string
	msg   string
	hint  string
	pos   position
}

// position is a 1-based line and column, counted in Unicode code points.
type position struct{ line, col int }

func (f finding) at(path string) Diagnostic {
	rule := ruleByID(f.rule)
	url := rule.URL
	if rule.URL == specFrontmatterURL {
		if u := fieldURL(f.field); u != "" {
			url = u
		}
	}
	return Diagnostic{
		Path: path, Field: f.field, Msg: f.msg,
		Rule: rule.ID, Severity: rule.Severity,
		Line: f.pos.line, Column: f.pos.col,
		Hint: f.hint, URL: url,
	}
}

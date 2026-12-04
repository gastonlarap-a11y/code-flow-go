package review

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// The scan a review runs in code before the model answers (REVIEW-044).
//
// A short list on purpose. Every rule here is one whose match is the problem — a credential in a
// recognisable format, a committed `.env`, a breakpoint, a focused test — because a scan that is
// wrong once in ten teaches people to skip the findings it writes. What needs judgement is the
// model's work. Only **added** lines are read: a secret that was already in the file is not this
// pull request's doing, and a review that blames it for one loses the reader.

const (
	categorySecret  = "hardcoded-secret"
	categoryEnvFile = "committed-env-file"
	categoryDebug   = "leftover-debug"
	categoryFocused = "focused-test"

	// maxPerCategory keeps one careless file from burying the review: past it, the rest are counted
	// in a note.
	maxPerCategory = 5
)

// secretRule is one credential format. Every pattern is anchored on the provider's own prefix and
// length, never on a variable's name: `password = "…"` is a guess, `ghp_` followed by thirty-six
// characters is a token.
type secretRule struct {
	what    string
	pattern *regexp.Regexp
}

var secretRules = []secretRule{
	{"una clave privada", regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----`)},
	{"una clave de acceso de AWS", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"un token de GitHub", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})\b`)},
	{"un token de Slack", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{20,}`)},
	{"una clave de API de Google", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{"una clave secreta de Stripe", regexp.MustCompile(`\b[sr]k_live_[0-9A-Za-z]{20,}\b`)},
	{"una clave de API de Anthropic", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{24,}`)},
	{"una clave de API de OpenAI", regexp.MustCompile(`\bsk-proj-[A-Za-z0-9_-]{24,}`)},
	{"un token de acceso de Azure DevOps", regexp.MustCompile(`\b[A-Za-z0-9]{76}AZDO[A-Za-z0-9]{4}\b`)},
}

// debugRule is a statement that stops or dumps, by the language it is one in.
type debugRule struct {
	extensions []string
	pattern    *regexp.Regexp
}

var debugRules = []debugRule{
	{[]string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".vue", ".svelte"}, regexp.MustCompile(`^\s*debugger\s*;?\s*$`)},
	{[]string{".py"}, regexp.MustCompile(`^\s*(?:breakpoint\(\)|import pdb\b|(?:pdb|ipdb)\.set_trace\(\))`)},
	{[]string{".go"}, regexp.MustCompile(`\b(?:spew\.Dump\(|runtime\.Breakpoint\(\))`)},
	{[]string{".rb"}, regexp.MustCompile(`^\s*(?:binding\.(?:pry|irb)|byebug|debugger)\s*$`)},
	{[]string{".php"}, regexp.MustCompile(`\b(?:var_dump|dd)\(`)},
	{[]string{".dart"}, regexp.MustCompile(`\bdebugger\(\)`)},
}

// focusedTest is a test runner told to run this test and skip every other one. It passes locally
// and in CI, which is the problem: the rest of the suite silently stopped running.
var (
	focusedTest    = regexp.MustCompile(`\b(?:describe|context|it|test)\.only\(|\b(?:fdescribe|fit|fcontext)\(`)
	focusableFiles = []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"}
)

// envTemplates are the `.env` files that are meant to be committed.
var envTemplates = []string{".example", ".sample", ".template", ".dist", ".defaults"}

// Prescan reads the added lines of a change for what can be known without a model.
func Prescan(files []git.FileDiff) findings.Detected {
	scan := prescan{counts: map[string]int{}}

	for _, file := range files {
		name := filePath(file)
		if name == "" || file.NewPath == nil {
			continue // a deletion adds nothing
		}
		if _, skipped := git.SkipReason(name); skipped {
			continue
		}

		if file.Status == "added" && isEnvFile(name) {
			scan.add(findings.Finding{
				Severity: "Crítico", Type: "Security Hotspot", Category: categoryEnvFile,
				Title:      "Se añade un archivo `.env` al repositorio",
				File:       name,
				Why:        fmt.Sprintf("%s es un archivo de entorno: suele llevar credenciales y, una vez en el historial de git, quedan ahí aunque se borre después.", name),
				Suggestion: "Quitarlo del commit, añadirlo a `.gitignore` y versionar en su lugar un `.env.example` sin valores reales. Si contenía credenciales, rotarlas.",
				Confidence: 95,
			})
			continue // its lines are the same finding
		}

		test := isTestPath(name)
		extension := strings.ToLower(path.Ext(name))
		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				if line.Origin != "+" || line.NewLineNo == nil {
					continue
				}
				number := int(*line.NewLineNo)
				scan.secrets(name, number, line.Content, test)
				if test {
					scan.focused(name, number, line.Content, extension)
				} else {
					scan.debug(name, number, line.Content, extension)
				}
			}
		}
	}
	return scan.result()
}

type prescan struct {
	found  []findings.Finding
	counts map[string]int
}

func (s *prescan) add(finding findings.Finding) {
	s.counts[finding.Category]++
	if s.counts[finding.Category] <= maxPerCategory {
		s.found = append(s.found, finding)
	}
}

// secrets reports a credential on an added line. The finding says what kind and where — never the
// value: a review is posted on the pull request, and quoting the secret would leak it a second time.
func (s *prescan) secrets(file string, number int, content string, test bool) {
	for _, rule := range secretRules {
		if !rule.pattern.MatchString(content) {
			continue
		}
		finding := findings.Finding{
			Severity: "Blocker", Type: "Vulnerabilidad", Category: categorySecret,
			Title:      "El cambio añade " + rule.what,
			File:       file,
			LineStart:  &number,
			LineEnd:    &number,
			Why:        fmt.Sprintf("%s:%d contiene %s en texto plano. Queda en el historial de git y la puede leer cualquiera con acceso al repositorio.", file, number, rule.what),
			Suggestion: "Revocar la credencial ahora — borrarla del código no la saca del historial — y leerla de una variable de entorno o de un almacén de credenciales.",
			Confidence: 100,
		}
		if test {
			// A fixture is the one place a credential-shaped string is often fake. Still worth a
			// look, not worth blocking a merge on.
			finding.Severity, finding.Type, finding.Confidence = "Mayor", "Security Hotspot", 70
			finding.Why = fmt.Sprintf("%s:%d contiene lo que parece %s. En un test suele ser un valor de ejemplo; si es real, queda en el historial de git.", file, number, rule.what)
			finding.Suggestion = "Confirmar que es un valor ficticio. Si es real, revocarlo y sustituirlo por uno de ejemplo."
		}
		s.add(finding)
		return // one finding per line, whatever else is on it
	}
}

func (s *prescan) debug(file string, number int, content, extension string) {
	for _, rule := range debugRules {
		if !hasExtension(extension, rule.extensions) || !rule.pattern.MatchString(content) {
			continue
		}
		s.add(findings.Finding{
			Severity: "Menor", Type: "Code Smell", Category: categoryDebug,
			Title:      "Queda una instrucción de depuración",
			File:       file,
			LineStart:  &number,
			LineEnd:    &number,
			Why:        fmt.Sprintf("%s:%d añade `%s`, que detiene la ejecución o vuelca estado: es una ayuda de depuración, no código para fusionar.", file, number, strings.TrimSpace(content)),
			Suggestion: "Quitar la línea.",
			Evidence:   strings.TrimSpace(content),
			Confidence: 95,
		})
		return
	}
}

func (s *prescan) focused(file string, number int, content, extension string) {
	if !hasExtension(extension, focusableFiles) || !focusedTest.MatchString(content) {
		return
	}
	s.add(findings.Finding{
		Severity: "Mayor", Type: "Bug", Category: categoryFocused,
		Title:      "Un test enfocado desactiva el resto de la suite",
		File:       file,
		LineStart:  &number,
		LineEnd:    &number,
		Why:        fmt.Sprintf("%s:%d marca un test como el único a ejecutar. El resto del archivo deja de correr y la suite sigue en verde, así que nadie lo nota.", file, number),
		Suggestion: "Quitar el `.only` (o el prefijo `f`) antes de fusionar.",
		Evidence:   strings.TrimSpace(content),
		Confidence: 95,
	})
}

func (s *prescan) result() findings.Detected {
	detected := findings.Detected{Findings: s.found, Notes: make([]string, 0)}
	if detected.Findings == nil {
		detected.Findings = make([]findings.Finding, 0)
	}
	for _, category := range []string{categorySecret, categoryEnvFile, categoryFocused, categoryDebug} {
		if extra := s.counts[category] - maxPerCategory; extra > 0 {
			detected.Notes = append(detected.Notes, fmt.Sprintf(
				"Hay %d caso(s) más de `%s` en el cambio que no se listan uno a uno.", extra, category))
		}
	}
	return detected
}

func filePath(file git.FileDiff) string {
	if file.NewPath != nil && *file.NewPath != "" {
		return *file.NewPath
	}
	if file.OldPath != nil {
		return *file.OldPath
	}
	return ""
}

// isEnvFile is true for `.env` and `.env.production`, false for `.env.example` and its kin.
func isEnvFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	if base != ".env" && !strings.HasPrefix(base, ".env.") {
		return false
	}
	for _, template := range envTemplates {
		if strings.HasSuffix(base, template) {
			return false
		}
	}
	return true
}

// isTestPath recognises a test or a fixture by the conventions of the languages this reviews.
func isTestPath(name string) bool {
	lower := strings.ToLower(name)
	base := path.Base(lower)
	for segment := range strings.SplitSeq(path.Dir(lower), "/") {
		switch segment {
		case "test", "tests", "__tests__", "testdata", "fixtures", "__fixtures__", "spec", "e2e", "mocks", "__mocks__":
			return true
		}
	}
	return strings.Contains(base, "_test.") || strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") || strings.HasPrefix(base, "test_")
}

func hasExtension(extension string, among []string) bool {
	return slices.Contains(among, extension)
}

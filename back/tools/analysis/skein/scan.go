package skein

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	ignorePrefix = "skein:ignore"

	// Номер строки, с которого нумеруются операторы и на который указывает ошибка имени файла.
	firstLine = 1

	// escapePrefixDistance — расстояние от открывающей кавычки E'...' до буквы E.
	escapePrefixDistance = 2
)

var (
	gooseAnnotationRe = regexp.MustCompile(`(?i)^\s*--\s*\+goose\s+(\S+)(?:\s+(\S+))?`)
	ignoreRe          = regexp.MustCompile(`(?i)^\s*--\s*skein:ignore\s+(.+?)\s*$`)
	ignoreInlineRe    = regexp.MustCompile(`(?i)^\s*[^-\s].*skein:ignore`)
	fileNameRe        = regexp.MustCompile(`^(\d{5})_[a-z0-9]+(?:_+[a-z0-9]+)*\.sql$`)
	dollarTagRe       = regexp.MustCompile(`^\$[A-Za-z_][A-Za-z0-9_]*\$|^\$\$`)
	snakeCaseRe       = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

type section int

const (
	sectionNone section = iota
	sectionUp
	sectionDown
)

type token struct {
	text string
	line int
}

// statement — один SQL-оператор: слова в нижнем регистре (для разбора) и как написаны (для сообщений).
type statement struct {
	words   []string
	orig    []string
	lines   []int
	line    int
	section section
	ignores map[Rule]struct{}
}

func (s *statement) word(i int) string {
	if i < 0 || i >= len(s.words) {
		return ""
	}
	return s.words[i]
}

func (s *statement) hasPrefix(prefix ...string) bool {
	return len(s.words) >= len(prefix) && slices.Equal(s.words[:len(prefix)], prefix)
}

// migrationFile — операторы файла и аннотации goose.
type migrationFile struct {
	path      string
	stmts     []*statement
	noTx      bool
	sectionOf []section // секция после обработки каждой строки файла
}

func (f *migrationFile) check() []Issue {
	c := &checker{file: f, issues: []Issue{}}
	created := map[string]bool{}
	last := sectionNone

	for _, s := range f.stmts {
		if s.section != last {
			clear(created)
			last = s.section
		}
		c.statement(s, created)
	}

	return c.issues
}

type parseState struct {
	section section
	inBlock bool
	noTx    bool
}

// applyGoose применяет аннотацию «-- +goose ...» к состоянию разбора.
func (p *parseState) applyGoose(command, arg string) {
	switch strings.ToLower(command) {
	case "up":
		p.section = sectionUp
	case "down":
		p.section = sectionDown
	case "statementbegin":
		p.inBlock = true
	case "statementend":
		p.inBlock = false
	case "no":
		if strings.EqualFold(arg, "transaction") {
			p.noTx = true
		}
	default:
	}
}

// parse разбирает файл миграции на операторы с учётом аннотаций goose и директив skein:ignore.
func parse(path, src string) (*migrationFile, error) {
	lines := strings.Split(src, "\n")
	f := &migrationFile{path: path, sectionOf: make([]section, len(lines))}
	ignores := map[int][]Rule{} // строка директивы → правила
	noSplit := make([]bool, len(lines))
	state := &parseState{}

	for n, line := range lines {
		text := strings.TrimSuffix(line, "\r")

		switch annotation := gooseAnnotationRe.FindStringSubmatch(text); {
		case annotation != nil:
			state.applyGoose(annotation[1], annotation[2])
		default:
			if err := collectIgnore(text, n+firstLine, path, ignores); err != nil {
				return nil, err
			}
		}

		f.sectionOf[n] = state.section
		noSplit[n] = state.inBlock
	}

	f.noTx = state.noTx
	f.stmts = splitStatements(scrub(src), f.sectionOf, noSplit)
	if err := f.attachIgnores(ignores); err != nil {
		return nil, err
	}

	return f, nil
}

// collectIgnore разбирает директиву skein:ignore, если строка — её комментарий.
func collectIgnore(text string, line int, path string, ignores map[int][]Rule) error {
	directive := ignoreRe.FindStringSubmatch(text)
	if directive == nil {
		if ignoreInlineRe.MatchString(text) {
			return fmt.Errorf("%s:%d: директива %s должна стоять отдельной строкой перед оператором: %w",
				path, line, ignorePrefix, errDirective)
		}
		return nil
	}

	rules, err := parseRules(directive[1])
	if err != nil {
		return fmt.Errorf("%s:%d: %w", path, line, err)
	}
	ignores[line] = rules

	return nil
}

// errDirective — признак ошибок в директивах skein:ignore.
var errDirective = errors.New("некорректная директива")

func parseRules(list string) ([]Rule, error) {
	var found []Rule
	for name := range strings.SplitSeq(list, ",") {
		rule, ok := ruleByName(name)
		if !ok {
			return nil, fmt.Errorf("неизвестное правило %q, допустимы: %s: %w", name, ruleNames(), errDirective)
		}
		found = append(found, rule)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("не указано правило: %w", errDirective)
	}
	return found, nil
}

func ruleByName(name string) (Rule, bool) {
	name = strings.TrimSpace(name)
	if slices.Contains(rules, Rule(name)) {
		return Rule(name), true
	}
	return "", false
}

func ruleNames() string {
	names := make([]string, len(rules))
	for i, rule := range rules {
		names[i] = string(rule)
	}
	return strings.Join(names, ", ")
}

// attachIgnores привязывает директивы к первому оператору, идущему после них.
func (f *migrationFile) attachIgnores(ignores map[int][]Rule) error {
	for line := range ignores {
		target := slices.IndexFunc(f.stmts, func(s *statement) bool { return s.line > line })
		if target < 0 {
			return fmt.Errorf("%s:%d: директива %s не относится ни к одному оператору: %w", f.path, line, ignorePrefix, errDirective)
		}

		s := f.stmts[target]
		if s.ignores == nil {
			s.ignores = map[Rule]struct{}{}
		}
		for _, rule := range ignores[line] {
			s.ignores[rule] = struct{}{}
		}
	}
	return nil
}

// splitStatements делит очищенный текст на операторы по «;» вне блоков StatementBegin/End.
func splitStatements(clean string, sectionOf []section, noSplit []bool) []*statement {
	c := collector{sectionOf: sectionOf}

	for n, line := range strings.Split(clean, "\n") {
		num := n + firstLine
		if noSplit[n] {
			c.add(line, num)

			continue
		}
		for {
			head, tail, found := strings.Cut(line, ";")
			c.add(head, num)
			if !found {
				break
			}
			c.end()
			line = tail
		}
	}
	c.end()

	return c.stmts
}

// collector накапливает строки текущего оператора.
type collector struct {
	stmts     []*statement
	cur       []string
	line      int // строка начала текущего оператора; 0 — оператор не начат
	sectionOf []section
}

func (c *collector) add(line string, num int) {
	if c.line == 0 && strings.TrimSpace(line) == "" {
		return
	}
	if c.line == 0 {
		c.line = num
	}
	c.cur = append(c.cur, line)
}

func (c *collector) end() {
	if c.line == 0 {
		return
	}
	if s := newStatement(strings.Join(c.cur, "\n"), c.line, sectionAt(c.sectionOf, c.line)); s != nil {
		c.stmts = append(c.stmts, s)
	}
	c.cur, c.line = nil, 0
}

func sectionAt(sectionOf []section, line int) section {
	if line-firstLine < len(sectionOf) {
		return sectionOf[line-firstLine]
	}
	return sectionNone
}

func newStatement(text string, line int, sec section) *statement {
	tokens := tokenize(text, line)
	if len(tokens) == 0 {
		return nil
	}
	s := &statement{words: make([]string, len(tokens)), orig: make([]string, len(tokens)), lines: make([]int, len(tokens)),
		line: line, section: sec}
	for i, t := range tokens {
		s.words[i] = strings.ToLower(t.text)
		s.orig[i] = t.text
		s.lines[i] = t.line
	}
	return s
}

// tokenize делит текст на слова, числа и скобки-запятые; кавычки идентификаторов отбрасываются.
func tokenize(text string, firstLine int) []token {
	var tokens []token
	var word strings.Builder
	wordLine, line := firstLine, firstLine

	flush := func() {
		if word.Len() == 0 {
			return
		}
		tokens = append(tokens, token{word.String(), wordLine})
		word.Reset()
	}

	for _, c := range text {
		switch {
		case c == '\n':
			flush()
			line++
		case c == '"': // кавычки идентификатора не попадают в слово
		case isWordChar(c):
			if word.Len() == 0 {
				wordLine = line
			}
			word.WriteRune(c)
		case c == '(' || c == ')' || c == ',':
			flush()
			tokens = append(tokens, token{string(c), line})
		default:
			flush()
		}
	}
	flush()

	return tokens
}

func isWordChar(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '$'
}

// scrub заменяет комментарии и содержимое литералов пробелами, сохраняя позиции символов
// и переносы строк — номера строк и столбцов остаются прежними. Идентификаторы в кавычках
// остаются на месте.
func scrub(src string) string {
	r := []rune(src)
	i := 0
	for i < len(r) {
		switch c := r[i]; {
		case c == '\'':
			i = skipString(r, i)
		case c == '"':
			i = skipQuoted(r, i)
		case c == '-' && runeAt(r, i+1) == '-':
			i = skipLineComment(r, i)
		case c == '/' && runeAt(r, i+1) == '*':
			i = skipBlockComment(r, i)
		case c == '$':
			i = skipDollarQuote(r, i)
		default:
			i++
		}
	}
	return string(r)
}

// blankRange затирает диапазон [from, to), оставляя переносы строк.
func blankRange(r []rune, from, to int) {
	for ; from < to && from < len(r); from++ {
		if r[from] != '\n' {
			r[from] = ' '
		}
	}
}

func runeAt(r []rune, i int) rune {
	if i < 0 || i >= len(r) {
		return 0
	}
	return r[i]
}

// skipString затирает строковый литерал '...' (учитывает E'...') и возвращает индекс после него.
func skipString(r []rune, i int) int {
	escaped := i > 0 && (r[i-1] == 'e' || r[i-1] == 'E') && !isWordChar(runeAt(r, i-escapePrefixDistance))

	for j := i + 1; j < len(r); j++ {
		switch {
		case r[j] == '\n': // незакрытый литерал — дальше разбираем как обычно
			blankRange(r, i, j)
			return j
		case r[j] == '\\' && escaped:
			j++
		case r[j] == '\'' && runeAt(r, j+1) == '\'':
			j++
		case r[j] == '\'':
			blankRange(r, i, j+1)
			return j + 1
		default:
		}
	}
	blankRange(r, i, len(r))
	return len(r)
}

// skipQuoted пропускает идентификатор "..." и возвращает индекс после него.
func skipQuoted(r []rune, i int) int {
	for j := i + 1; j < len(r); j++ {
		if r[j] != '"' {
			continue
		}
		if runeAt(r, j+1) == '"' { // "" внутри идентификатора
			j++
			continue
		}
		return j + 1
	}
	return len(r)
}

func skipLineComment(r []rune, i int) int {
	j := i
	for j < len(r) && r[j] != '\n' {
		j++
	}
	blankRange(r, i, j)
	return j
}

// skipBlockComment затирает блочный комментарий; в PostgreSQL они вкладываются.
func skipBlockComment(r []rune, i int) int {
	depth, j := 0, i
	for j < len(r) {
		switch {
		case r[j] == '/' && runeAt(r, j+1) == '*':
			depth++
			j += 2
		case r[j] == '*' && runeAt(r, j+1) == '/':
			depth--
			j += 2
		default:
			j++
		}
		if depth == 0 {
			break
		}
	}
	blankRange(r, i, j)
	return j
}

// skipDollarQuote затирает литерал $$...$$ или $tag$...$tag$.
func skipDollarQuote(r []rune, i int) int {
	tag := dollarTagRe.FindString(string(r[i:]))
	if tag == "" {
		return i + 1
	}
	end := strings.Index(string(r[i+len(tag):]), tag)
	if end < 0 {
		blankRange(r, i, len(r))
		return len(r)
	}
	stop := i + len(tag) + end + len(tag)
	blankRange(r, i, stop)
	return stop
}

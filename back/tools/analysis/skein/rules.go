package skein

import (
	"fmt"
	"slices"
	"strings"
)

const (
	levelSep    = "__"
	idxSuffix   = "idx"
	uidxSuffix  = "uidx"
	ascKeyword  = "asc"
	descKeyword = "desc"

	// ifNotExistsWords — сколько слов занимает «IF NOT EXISTS» после ключевого слова.
	ifNotExistsWords = 4
	// sortableWords — «col asc|desc».
	sortableWords = 2
	// schemaTableWords — «schema table»: точка не является словом.
	schemaTableWords = 2
)

//nolint:gochecknoglobals // неизменяемые справочники ключевых слов SQL
var (
	// dropClauseKeywords — что можно DROP из таблицы, не удаляя колонку.
	dropClauseKeywords = []string{"constraint", "default", "not", "primary", "unique", "foreign", "check",
		"expression", "identity", "owned", "rule", "trigger", "if"}
	// addClauseKeywords — что можно ADD к таблице, кроме колонок.
	addClauseKeywords = []string{"constraint", "primary", "unique", "foreign", "check", "exclude", "period"}
	// tableItemKeywords — элементы CREATE TABLE, не являющиеся колонками.
	tableItemKeywords = []string{"constraint", "primary", "unique", "foreign", "check", "exclude", "like", "period"}
)

// indexTarget — таблица и колонки, по которым построен индекс.
type indexTarget struct {
	table   string
	columns []string
	// simple — false, если индекс по выражению или с USING <method>.
	simple bool
}

type checker struct {
	file   *migrationFile
	issues []Issue
}

// reportf добавляет нарушение, если правило не отключено директивой; слово i задаёт строку.
func (c *checker) reportf(s *statement, i int, rule Rule, format string, args ...any) {
	if _, ok := s.ignores[rule]; ok {
		return
	}
	line := s.lines[max(min(i, len(s.lines)-1), 0)]
	c.issues = append(c.issues, Issue{File: c.file.path, Line: line, Rule: rule, Msg: fmt.Sprintf(format, args...)})
}

// checkSnakeCase требует snake_case у слова i (в оригинальном написании).
func (c *checker) checkSnakeCase(s *statement, i int, what string) {
	if !snakeCaseRe.MatchString(s.orig[i]) {
		c.reportf(s, i, RuleNaming, "%s %q: ожидается snake_case", what, s.orig[i])
	}
}

func (c *checker) statement(s *statement, created map[string]bool) {
	switch {
	case s.hasPrefix("create", "index"), s.hasPrefix("create", "unique", "index"):
		c.createIndex(s, created)
	case s.hasPrefix("create", "table"):
		c.createTable(s, created)
	case s.hasPrefix("alter", "table"):
		c.alterTable(s)
	default:
	}
}

func (c *checker) createTable(s *statement, created map[string]bool) {
	i := objectIndex(s, 1)  // имя таблицы после "create table"
	if s.word(i+1) != "(" { // CREATE TABLE ... AS SELECT / LIKE / PARTITION OF
		return
	}
	table := s.word(i)
	c.checkSnakeCase(s, i, "таблица")
	created[table] = true

	items, _ := parenItems(s.words, i+1)
	for _, item := range items {
		if item[0] < item[1] && !slices.Contains(tableItemKeywords, s.word(item[0])) {
			c.checkSnakeCase(s, item[0], "колонка")
		}
	}
}

func (c *checker) createIndex(s *statement, created map[string]bool) {
	keyword := 1 // "index"
	unique := s.word(keyword) == "unique"
	if unique {
		keyword++
	}

	concurrent := s.word(keyword+1) == "concurrently"
	if concurrent {
		keyword++
	}

	i := objectIndex(s, keyword)
	if i >= len(s.words) {
		return
	}
	target := findIndexTarget(s.words, i)

	switch {
	case concurrent && !c.file.noTx:
		c.reportf(s, i, RuleIndexConcurrent,
			"CREATE INDEX CONCURRENTLY не работает внутри транзакции: добавьте в миграцию «-- +goose NO TRANSACTION»")
	case !concurrent && !created[target.table]:
		c.reportf(s, i, RuleIndexConcurrent,
			"CREATE INDEX без CONCURRENTLY блокирует запись в таблицу %q на время построения", target.table)
	default:
	}

	if !target.simple {
		c.checkSnakeCase(s, i, "индекс")
		return
	}

	suffix := idxSuffix
	if unique {
		suffix = uidxSuffix
	}
	want := target.table + levelSep + strings.Join(target.columns, levelSep) + levelSep + suffix
	if s.word(i) != want {
		c.reportf(s, i, RuleNaming, "индекс %q: ожидается %q (<table>__<колонки>__idx)", s.word(i), want)
	}
}

// objectIndex возвращает индекс имени объекта после ключевого слова at с необязательным IF NOT EXISTS.
func objectIndex(s *statement, at int) int {
	if s.word(at+1) == "if" { // if not exists
		return at + ifNotExistsWords
	}
	return at + 1
}

func (c *checker) alterTable(s *statement) {
	depth := depths(s.words)
	for i := 2; i < len(s.words); i++ { // пропускаем "alter table"
		switch s.words[i] {
		case "add":
			i = c.addClause(s, i, depth)
		case "drop":
			c.dropClause(s, i)
		default:
		}
	}
}

// addClause проверяет ADD [COLUMN] ... и возвращает индекс последнего обработанного слова.
func (c *checker) addClause(s *statement, i int, depth []int) int {
	j := i + 1
	if s.word(j) == "column" {
		j++
	}
	if s.word(j) == "if" { // if not exists
		j += 3
	}
	if j >= len(s.words) {
		return i
	}

	if s.word(j) == "(" { // ADD (col1 type, col2 type)
		items, end := parenItems(s.words, j)
		for _, item := range items {
			c.columnDef(s, item[0], item[1])
		}
		return end - 1
	}
	if slices.Contains(addClauseKeywords, s.word(j)) {
		return i
	}

	k := j
	for k < len(s.words) && (s.words[k] != "," || depth[k] != 0) {
		k++
	}
	c.columnDef(s, j, k)
	return k - 1
}

func (c *checker) columnDef(s *statement, from, to int) {
	if from >= to || slices.Contains(addClauseKeywords, s.word(from)) {
		return
	}
	c.checkSnakeCase(s, from, "колонка")

	def := s.words[from:to]
	if s.section == sectionUp && !slices.Contains(def, "default") {
		c.reportf(s, from, RuleColumnDefault,
			"ADD COLUMN %q без DEFAULT; если это осознанно — пометьте «-- skein:ignore column-default»", s.word(from))
	}
}

// dropClause помечает DROP [COLUMN] в секции up: в down это штатный откат ADD COLUMN.
func (c *checker) dropClause(s *statement, i int) {
	if s.section != sectionUp {
		return
	}
	j := i + 1
	if s.word(j) == "column" {
		j++
	}
	if s.word(j) == "if" { // if exists
		j += 2
	}
	if slices.Contains(dropClauseKeywords, s.word(j)) {
		return
	}

	column := s.word(j)
	if column == "(" { // DROP (col1, col2), PostgreSQL 17
		column = "(...)"
	}
	c.reportf(s, j, RuleDropColumn,
		"DROP COLUMN %s безвозвратно удаляет данные; если это осознанно — пометьте «-- skein:ignore drop-column»", column)
}

// depths возвращает число открытых скобок перед словом i.
func depths(w []string) []int {
	d := make([]int, len(w))
	open := 0
	for i, word := range w {
		d[i] = open
		switch word {
		case "(":
			open++
		case ")":
			open--
		default:
		}
	}
	return d
}

// parenItems возвращает границы [start, end) элементов списка в скобках w[open], разделённых
// запятыми на верхнем уровне, и индекс после закрывающей скобки.
func parenItems(w []string, open int) ([][2]int, int) {
	items := [][2]int{}
	depth, start := 0, open+1

	for i := open; i < len(w); i++ {
		switch w[i] {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return append(items, [2]int{start, i}), i + 1
			}
		case ",":
			if depth == 1 {
				items = append(items, [2]int{start, i})
				start = i + 1
			}
		default:
		}
	}

	return append(items, [2]int{start, len(w)}), len(w)
}

// findIndexTarget находит таблицу и колонки после ON в CREATE INDEX.
func findIndexTarget(w []string, from int) indexTarget {
	depth := depths(w)
	on := -1
	for i := from; i < len(w) && on < 0; i++ {
		if depth[i] == 0 && w[i] == "on" {
			on = i
		}
	}

	open := on + 1
	for open < len(w) && w[open] != "(" {
		open++
	}
	if on < 0 || open >= len(w) {
		return indexTarget{}
	}

	target := indexTable(w[on+1 : open])
	target.simple = target.simple && indexColumns(w, open, &target)

	return target
}

// indexTable читает таблицу из слов между ON и скобкой; simple=false, если шаблон имени неприменим.
func indexTable(between []string) indexTarget {
	if len(between) == 0 {
		return indexTarget{}
	}
	// schema.table — точка не является словом, поэтому имя таблицы последнее.
	table := between[len(between)-1]

	if using := slices.Index(between, "using"); using > 0 { // USING <method> (expr)
		return indexTarget{table: between[using-1]}
	}
	if len(between) > schemaTableWords {
		return indexTarget{table: table}
	}

	return indexTarget{table: table, simple: true}
}

// indexColumns собирает имена колонок индекса и сообщает, все ли они простые (без выражений).
func indexColumns(w []string, open int, target *indexTarget) bool {
	items, _ := parenItems(w, open)

	for _, item := range items {
		column := w[item[0]:item[1]]
		sortable := len(column) == sortableWords && (column[1] == ascKeyword || column[1] == descKeyword)
		if len(column) == 0 || (len(column) > 1 && !sortable) {
			return false
		}
		target.columns = append(target.columns, column[0])
	}

	return len(items) > 0
}

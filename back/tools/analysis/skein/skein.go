// Package skein проверяет SQL-миграции goose на операции, небезопасные для production.
//
// Правила (имена используются в директиве skein:ignore):
//
//	naming           имена не по конвенции проекта: файл NNNNN_snake_case.sql,
//	                 таблицы и колонки в snake_case, индекс <table>__<col1>__col2>__idx;
//	index-concurrent CREATE INDEX без CONCURRENTLY либо с CONCURRENTLY в миграции
//	                 без «-- +goose NO TRANSACTION»;
//	drop-column      DROP COLUMN;
//	column-default   ADD COLUMN без DEFAULT.
//
// Правило отключается для одного оператора комментарием на отдельной строке перед ним:
//
//	-- skein:ignore drop-column
//	ALTER TABLE "users" DROP COLUMN "legacy_id";
package skein

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Rule — имя правила.
type Rule string

// Правила skein.
const (
	RuleNaming          Rule = "naming"
	RuleIndexConcurrent Rule = "index-concurrent"
	RuleDropColumn      Rule = "drop-column"
	RuleColumnDefault   Rule = "column-default"
)

// rules — все правила; порядок задаёт их порядок в сообщениях об ошибках.
//
//nolint:gochecknoglobals // перечень правил — контракт пакета
var rules = []Rule{RuleNaming, RuleIndexConcurrent, RuleDropColumn, RuleColumnDefault}

// Issue — одно найденное нарушение.
type Issue struct {
	File string
	Line int
	Rule Rule
	Msg  string
}

// String — формат file:line: [rule] msg, как у остальных линтеров.
func (i Issue) String() string {
	return i.File + ":" + strconv.Itoa(i.Line) + ": [" + string(i.Rule) + "] " + i.Msg
}

// Check проверяет содержимое одного файла миграции; path подставляется в сообщения.
func Check(path string, src string) ([]Issue, error) {
	issues := []Issue{}

	if !fileNameRe.MatchString(filepath.Base(path)) {
		issues = append(issues, Issue{
			File: path,
			Line: firstLine,
			Rule: RuleNaming,
			Msg:  fmt.Sprintf("имя файла %q, ожидается NNNNN_snake_case.sql", filepath.Base(path)),
		})
	}

	f, err := parse(path, src)
	if err != nil {
		return nil, err
	}

	return append(issues, f.check()...), nil
}

// CheckDir проверяет все *.sql в каталоге dir (без рекурсии) и повторные номера версий.
func CheckDir(dir string) ([]Issue, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("skein: read %s: %w", dir, err)
	}

	issues := []Issue{}
	versions := map[string]string{}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}

		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("skein: read %s: %w", path, err)
		}

		found, err := Check(path, string(src))
		if err != nil {
			return nil, err
		}
		issues = append(issues, found...)

		version, _, _ := strings.Cut(name, "_")
		if prev, ok := versions[version]; ok {
			issues = append(issues, Issue{
				File: path,
				Line: firstLine,
				Rule: RuleNaming,
				Msg:  "версия " + version + " уже занята миграцией " + prev,
			})
		} else {
			versions[version] = name
		}
	}

	// os.ReadDir уже отсортирован по имени; доканчиваем порядком строк внутри файла.
	slices.SortStableFunc(issues, func(a, b Issue) int {
		if byFile := strings.Compare(a.File, b.File); byFile != 0 {
			return byFile
		}
		return a.Line - b.Line
	})

	return issues, nil
}

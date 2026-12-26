package skein

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validName = "00001_test.sql"

func TestCheck(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name    string
		file    string
		src     string
		want    []Issue
		wantErr string // подстрока сообщения ошибки; пусто — ошибки нет
	}

	tests := []testCase{
		{
			name: "чистая миграция",
			src: `-- +goose up
CREATE TABLE IF NOT EXISTS "widgets" (
    "id" CHAR(26) PRIMARY KEY,
    "owner_id" CHAR(26) NOT NULL,
    "is_active" BOOLEAN NOT NULL DEFAULT true,
    UNIQUE ("owner_id", "is_active")
);

CREATE INDEX IF NOT EXISTS "widgets__owner_id__idx" ON "widgets" ("owner_id");

ALTER TABLE "users" ADD COLUMN IF NOT EXISTS "seen_at" TIMESTAMPTZ DEFAULT NOW();

-- +goose down
ALTER TABLE "users" DROP COLUMN "seen_at";
DROP TABLE IF EXISTS "widgets";
`,
			// seen_at в down удаляется штатно — это не нарушение.
			want: nil,
		},
		{
			name: "колонка без DEFAULT",
			src: `-- +goose up
ALTER TABLE "users"
    ADD COLUMN "seen_at" TIMESTAMPTZ;
`,
			want: []Issue{{Line: 3, Rule: RuleColumnDefault}},
		},
		{
			name: "колонка с DEFAULT и несколько действий",
			src: `-- +goose up
ALTER TABLE "users"
    ADD COLUMN "a" INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT "users_a_key" UNIQUE ("a"),
    ADD COLUMN "b" NUMERIC(10, 2) NOT NULL DEFAULT 0;
`,
			want: nil,
		},
		{
			name: "список колонок в скобках",
			src: `-- +goose up
ALTER TABLE "users" ADD (
    "a" INTEGER,
    "b" INTEGER DEFAULT 0,
    "c" TEXT
);
`,
			want: []Issue{{Line: 3, Rule: RuleColumnDefault}, {Line: 5, Rule: RuleColumnDefault}},
		},
		{
			name: "колонка без DEFAULT в down не нарушением",
			src: `-- +goose up
-- +goose down
ALTER TABLE "users" ADD COLUMN "legacy" TEXT;
`,
			want: nil,
		},
		{
			name: "DROP COLUMN",
			src: `-- +goose up
ALTER TABLE "users" DROP COLUMN IF EXISTS "legacy";

ALTER TABLE "users" DROP CONSTRAINT "users_legacy_key", DROP "other";
`,
			want: []Issue{{Line: 2, Rule: RuleDropColumn}, {Line: 4, Rule: RuleDropColumn}},
		},
		{
			name: "ignore относится к первому оператору после себя",
			src:  "-- skein:ignore drop-column\n-- +goose up\nALTER TABLE \"users\" DROP COLUMN \"legacy\";\nALTER TABLE \"users\" DROP COLUMN \"other\";\n",
			want: []Issue{{Line: 4, Rule: RuleDropColumn}},
		},
		{
			name:    "ignore без следующего оператора",
			src:     "-- +goose up\nSELECT 1;\n-- skein:ignore drop-column\n",
			wantErr: "не относится ни к одному оператору",
		},
		{
			name: "ignore отключает только указанное правило",
			src: `-- +goose up
-- skein:ignore drop-column
ALTER TABLE "users"
    DROP COLUMN "legacy",
    ADD COLUMN "replaced_by" TEXT;
`,
			want: []Issue{{Line: 5, Rule: RuleColumnDefault}},
		},
		{
			name: "индекс без CONCURRENTLY",
			src: `-- +goose up
CREATE INDEX IF NOT EXISTS "users__email__idx" ON "users" ("email");
`,
			want: []Issue{{Line: 2, Rule: RuleIndexConcurrent}},
		},
		{
			name: "индекс с CONCURRENTLY в транзакции",
			src: `-- +goose up
CREATE INDEX CONCURRENTLY IF NOT EXISTS "users__email__idx" ON "users" ("email");
`,
			want: []Issue{{Line: 2, Rule: RuleIndexConcurrent}},
		},
		{
			name: "индекс с CONCURRENTLY вне транзакции",
			src: `-- +goose NO TRANSACTION
-- +goose up
CREATE INDEX CONCURRENTLY IF NOT EXISTS "users__email__idx" ON "users" ("email");

-- +goose down
DROP INDEX CONCURRENTLY IF EXISTS "users__email__idx";
`,
			want: nil,
		},
		{
			name: "имя индекса не по конвенции",
			src: `-- +goose NO TRANSACTION
-- +goose up
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS "idx_users_email" ON "public"."users" ("email" DESC);
`,
			want: []Issue{{Line: 3, Rule: RuleNaming}},
		},
		{
			name: "уникальный индекс с суффиксом uidx",
			src: `-- +goose NO TRANSACTION
-- +goose up
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS "users__email__uidx" ON "users" ("email");
`,
			want: nil,
		},
		{
			name: "выражение в индексе освобождает от шаблона имени",
			src: `-- +goose up
CREATE TABLE "documents" ("body" TEXT);
CREATE INDEX "documents_body_search" ON "documents" USING gin (to_tsvector('english', "body"));
`,
			want: nil,
		},
		{
			name: "не snake_case",
			src: `-- +goose up
CREATE TABLE IF NOT EXISTS "UserProfiles" (
    "Id" CHAR(26) PRIMARY KEY,
    "createdAt" TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE "users" ADD COLUMN "isActive" BOOLEAN NOT NULL DEFAULT FALSE;
`,
			want: []Issue{
				{Line: 2, Rule: RuleNaming},
				{Line: 3, Rule: RuleNaming},
				{Line: 4, Rule: RuleNaming},
				{Line: 7, Rule: RuleNaming},
			},
		},
		{
			name: "имя файла не по конвенции",
			file: "11_Add-Last-Login.sql",
			src:  "-- +goose up\nSELECT 1;\n",
			want: []Issue{{Line: 1, Rule: RuleNaming}},
		},
		{
			name: "литералы и комментарии не разбираются как SQL",
			src: `-- +goose up
INSERT INTO "notes" ("body") VALUES ('; ALTER TABLE "users" DROP COLUMN "x" -- ');
UPDATE "notes" SET "body" = E'it\'s; /* DROP COLUMN "y" */', "alt" = $tag$ DROP COLUMN "z" $tag$;

-- ALTER TABLE "users" DROP COLUMN "in_comment";
/* ALTER TABLE "users" /* вложенно */ DROP COLUMN "in_block"; */
ALTER TABLE "users" DROP COLUMN "real";
`,
			want: []Issue{{Line: 7, Rule: RuleDropColumn}},
		},
		{
			name: "StatementBegin не делится по точке с запятой",
			src: `-- +goose up
-- +goose StatementBegin
CREATE FUNCTION "drop_column_guard"() RETURNS trigger AS $$
BEGIN
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
SELECT 1;
-- +goose StatementBegin
ALTER TABLE "users" DROP COLUMN "still_checked";
-- +goose StatementEnd
`,
			want: []Issue{{Line: 11, Rule: RuleDropColumn}},
		},
		{
			name: "несколько операторов в одной строке",
			src:  "-- +goose up\nALTER TABLE \"users\" DROP COLUMN \"a\"; ALTER TABLE \"users\" DROP COLUMN \"b\";\n",
			want: []Issue{{Line: 2, Rule: RuleDropColumn}, {Line: 2, Rule: RuleDropColumn}},
		},
		{
			name: "CRLF-переносы и секция до up",
			src:  "ALTER TABLE \"users\" DROP COLUMN \"before_up\";\r\n-- +goose up\r\nALTER TABLE \"users\" DROP COLUMN \"a\";\r\n",
			want: []Issue{{Line: 3, Rule: RuleDropColumn}},
		},
		{
			name:    "неизвестное правило в ignore",
			src:     "-- skein:ignore no-such-rule\n-- +goose up\nSELECT 1;\n",
			wantErr: "неизвестное правило",
		},
		{
			name:    "ignore не на отдельной строке",
			src:     "-- +goose up\nALTER TABLE \"users\" DROP COLUMN \"a\"; -- skein:ignore drop-column\n",
			wantErr: "отдельной строкой",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			name := test.file
			if name == "" {
				name = validName
			}

			issues, err := Check(name, test.src)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				assert.Nil(t, issues)

				return
			}
			require.NoError(t, err)

			for i := range issues {
				issues[i].File, issues[i].Msg = "", ""
			}
			if len(issues) == 0 {
				issues = nil
			}
			assert.Equal(t, test.want, issues)
		})
	}
}

func TestCheckDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	files := map[string]string{
		"00002_users__add__flag.sql": "-- +goose up\nALTER TABLE \"users\" ADD COLUMN \"Flag\" BOOLEAN NOT NULL DEFAULT FALSE;\n",
		"00002_again.sql":            "-- +goose up\nSELECT 1;\n",
		"00001_init.sql":             "-- +goose up\nSELECT 1;\n",
		"README.md":                  "not a migration",
		"nested/00003_nested.sql":    "-- +goose up\nSELECT 1;\n",
	}
	for name, src := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
	}

	issues, err := CheckDir(dir)
	require.NoError(t, err)

	for i := range issues {
		issues[i].Msg = ""
	}
	assert.Equal(t, []Issue{
		{File: filepath.Join(dir, "00002_users__add__flag.sql"), Line: 1, Rule: RuleNaming},
		{File: filepath.Join(dir, "00002_users__add__flag.sql"), Line: 2, Rule: RuleNaming},
	}, issues)
}

func TestCheckDirMessages(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, src := range map[string]string{
		"00001_a.sql": "-- +goose up\nSELECT 1;\n",
		"00001_b.sql": "-- +goose up\nSELECT 1;\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
	}

	issues, err := CheckDir(dir)
	require.NoError(t, err)
	require.Len(t, issues, 1)
	assert.Equal(t, "версия 00001 уже занята миграцией 00001_a.sql", issues[0].Msg)
	assert.Equal(t, filepath.Join(dir, "00001_b.sql"), issues[0].File)

	_, err = CheckDir(filepath.Join(dir, "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestIssueString(t *testing.T) {
	t.Parallel()

	issue := Issue{File: "migrations/00001_init.sql", Line: 7, Rule: RuleDropColumn, Msg: "msg"}
	assert.Equal(t, "migrations/00001_init.sql:7: [drop-column] msg", issue.String())
}

// FuzzCheck — произвольный ввод не паникует и не выходит за границы файла.
func FuzzCheck(f *testing.F) {
	f.Add("-- +goose up\nALTER TABLE \"users\" DROP COLUMN \"a\";")
	f.Add("-- skein:ignore drop-column, column-default\n-- +goose up\nCREATE INDEX \"i\" ON \"t\" ((a));")
	f.Add("SELECT ';\n")
	f.Add("$$ $tag$ \"a\"\"b\" /* /* */ E'\\'")
	f.Add("\"\x00'--")
	f.Add("-- +goose StatementBegin\n;\n-- +goose StatementEnd\n-- +goose NO TRANSACTION\nALTER TABLE t ADD (a int, b")
	f.Add("00skein:ignore00")
	f.Add("CREATE INDEX ON(")

	f.Fuzz(func(t *testing.T, src string) {
		issues, err := Check(validName, src)
		if err != nil { // ошибочная директива — штатная ошибка, проверять нечего
			return
		}

		for _, issue := range issues {
			assert.GreaterOrEqual(t, issue.Line, firstLine)
			assert.LessOrEqual(t, issue.Line, strings.Count(src, "\n")+firstLine)
		}
	})
}

// FuzzScrub — очистка сохраняет число рун и позиции переносов строк, иначе поедут номера строк.
func FuzzScrub(f *testing.F) {
	f.Add("a 'b\nc' -- d\ne")
	f.Add("$tag$ x $tag$ $$ y $$ \"z\" /* /* */ */")
	f.Add("E'it\\'s' 'unterminated\n'next'")
	f.Add("\xff\n")

	f.Fuzz(func(t *testing.T, src string) {
		clean := scrub(src)

		assert.Equal(t, utf8.RuneCountInString(src), utf8.RuneCountInString(clean))
		assert.Equal(t, newlineRuneIndexes(src), newlineRuneIndexes(clean))
	})
}

// newlineRuneIndexes возвращает порядковые номера рун-переносов строк.
func newlineRuneIndexes(s string) []int {
	var indexes []int
	at := 0
	for _, r := range s {
		if r == '\n' {
			indexes = append(indexes, at)
		}
		at++
	}
	return indexes
}

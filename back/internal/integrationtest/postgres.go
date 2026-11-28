// Package integrationtest — помощники для интеграционных тестов с реальным
// Postgres через testcontainers. Пакет импортируется только тестами с
// билд-тегом integration && postgres, в обычную unit-сборку он не попадает.
package integrationtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	testDBUser     = "klubok"
	testDBPassword = "klubok"
	testDBName     = "klubok_test"
)

// Postgres — поднятый контейнер postgres с применёнными миграциями проекта.
type Postgres struct {
	container *postgres.PostgresContainer

	Host     string
	Port     int
	User     string
	Password string
	Database string

	pool *pgxpool.Pool
}

// StartPostgres поднимает контейнер postgres:17-alpine (тот же образ, что у
// проекта) и накатывает миграции из back/migrations. Возвращается уже после
// готовности БД. При ошибке контейнер гасится.
func StartPostgres(ctx context.Context) (*Postgres, error) {
	ctr, err := postgres.Run(ctx,
		"postgres:17-alpine",
		postgres.WithDatabase(testDBName),
		postgres.WithUsername(testDBUser),
		postgres.WithPassword(testDBPassword),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, fmt.Errorf("run postgres container: %w", err)
	}

	p := &Postgres{
		container: ctr,
		User:      testDBUser,
		Password:  testDBPassword,
		Database:  testDBName,
	}

	cleanup := func(cause error) (*Postgres, error) {
		_ = ctr.Terminate(context.WithoutCancel(ctx))

		return nil, fmt.Errorf("start postgres: %w", cause)
	}

	p.Host, err = ctr.Host(ctx)
	if err != nil {
		return cleanup(fmt.Errorf("container host: %w", err))
	}

	port, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		return cleanup(fmt.Errorf("container port: %w", err))
	}
	p.Port = int(port.Num())

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return cleanup(fmt.Errorf("container dsn: %w", err))
	}

	if err := applyMigrations(ctx, dsn); err != nil {
		return cleanup(err)
	}

	p.pool, err = pgxpool.New(ctx, dsn)
	if err != nil {
		return cleanup(fmt.Errorf("new pool: %w", err))
	}

	if err := p.pool.Ping(ctx); err != nil {
		return cleanup(fmt.Errorf("ping: %w", err))
	}

	return p, nil
}

// Pool возвращает пул соединений к БД.
func (p *Postgres) Pool() *pgxpool.Pool {
	return p.pool
}

// Terminate закрывает пул и гасит контейнер.
func (p *Postgres) Terminate(ctx context.Context) {
	if p.pool != nil {
		p.pool.Close()
	}

	_ = p.container.Terminate(ctx)
}

// TruncateAll очищает все таблицы public-схемы — изоляция тестов друг от друга
// без пересоздания контейнера.
func (p *Postgres) TruncateAll(ctx context.Context) error {
	rows, err := p.pool.Query(ctx, "SELECT tablename FROM pg_tables WHERE schemaname = 'public'")
	if err != nil {
		return fmt.Errorf("list tables: %w", err)
	}

	var tables []string

	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()

			return fmt.Errorf("scan table name: %w", err)
		}

		tables = append(tables, name)
	}
	rows.Close()

	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate tables: %w", err)
	}

	quoted := make([]string, 0, len(tables))
	for _, name := range tables {
		quoted = append(quoted, "\""+name+"\"")
	}

	slices.Sort(quoted)

	sql := "TRUNCATE TABLE " + strings.Join(quoted, ", ") + " RESTART IDENTITY CASCADE"
	if _, err := p.pool.Exec(ctx, sql); err != nil {
		return fmt.Errorf("truncate: %w", err)
	}

	return nil
}

// applyMigrations накатывает up-секции goose-миграций в порядке возрастания имён
// файлов. goose-библиотека для этого не нужна: формат миграций проекта простой
// (только -- +goose up / -- +goose down), up-секция выполняется одним запросом
// через simple protocol — PostgreSQL сам разберёт набор стейтментов.
func applyMigrations(ctx context.Context, dsn string) error {
	dir, err := migrationsDir()
	if err != nil {
		return err
	}

	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".sql" {
			continue
		}

		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", entry.Name(), err)
		}

		if _, err := conn.Exec(ctx, migrationUpSQL(content)); err != nil {
			return fmt.Errorf("apply migration %s: %w", entry.Name(), err)
		}
	}

	return nil
}

// migrationUpSQL отрезает down-секцию: выполняется только часть файла после
// "-- +goose up". goose-комментарии не мешают — это обычные SQL-комментарии.
func migrationUpSQL(content []byte) string {
	text := string(content)

	if idx := strings.Index(text, "-- +goose down"); idx >= 0 {
		text = text[:idx]
	}

	return text
}

// migrationsDir возвращает каталог миграций проекта относительно этого файла:
// back/internal/integrationtest -> back/migrations.
func migrationsDir() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("integrationtest: cannot locate source file")
	}

	return filepath.Join(filepath.Dir(file), "..", "..", "migrations"), nil
}

package b

import "context"

type Stmt interface {
	Exec(ctx context.Context) error
}

// NotATx – нет Commit, Begin не считается транзакцией.
type NotATx interface {
	Rollback(ctx context.Context) error
	Exec(ctx context.Context) error
}

type NotAPool interface {
	Begin(ctx context.Context) (NotATx, error)
}

func okNotATransaction(ctx context.Context, p NotAPool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)

	return tx.Rollback(ctx)
}

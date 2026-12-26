package a

import "context"

type Tx interface {
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
	Exec(ctx context.Context) error
}

type Pool interface {
	Begin(ctx context.Context) (Tx, error)
}

type PoolTx interface {
	BeginTx(ctx context.Context) (Tx, error)
}

func okBeforeBegin(p Pool) error {
	return nil // no tx yet
}

func okBeginError(ctx context.Context, p Pool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)
	if err := tx.Rollback(ctx); err != nil {
		return err
	}

	return nil
}

func leakInBranch(ctx context.Context, p Pool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(ctx); err != nil {
		return err // want `transaction is not finished with Rollback or Commit before return`
	}

	return tx.Rollback(ctx)
}

func okRollbackBeforeReturn(ctx context.Context, p Pool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(ctx); err != nil {
		_ = tx.Rollback(ctx)

		return err
	}

	return tx.Commit(ctx)
}

func okDeferredRollback(ctx context.Context, p Pool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := tx.Exec(ctx); err != nil {
		return err
	}

	return nil
}

func okReturnTx(ctx context.Context, p Pool) (Tx, error) {
	tx, err := p.Begin(ctx)
	if err != nil {
		return nil, err
	}
	_ = tx.Exec(ctx)

	return tx, nil
}

func leakFallOffEnd(ctx context.Context, p Pool) {
	tx, err := p.Begin(ctx)
	if err != nil {
		return
	}
	_ = tx.Exec(ctx)
} // want `transaction is not finished with Rollback or Commit before function end`

func leakOneBranch(ctx context.Context, p Pool, flag bool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)
	if flag {
		_ = tx.Rollback(ctx)

		return nil
	}

	return nil // want `transaction is not finished with Rollback or Commit before return`
}

func okBothBranchesClosed(ctx context.Context, p Pool, flag bool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)
	if flag {
		_ = tx.Rollback(ctx)
	} else {
		_ = tx.Commit(ctx)
	}

	return nil
}

func leakInSwitch(ctx context.Context, p Pool, n int) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)
	switch n {
	case 1:
		_ = tx.Rollback(ctx)
	case 2:
		return nil // want `transaction is not finished with Rollback or Commit before return`
	default:
		_ = tx.Commit(ctx)
	}

	return nil // want `transaction is not finished with Rollback or Commit before return`
}

func leakInLoop(ctx context.Context, p Pool, xs []int) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	for range xs {
		if err := tx.Exec(ctx); err != nil {
			return err // want `transaction is not finished with Rollback or Commit before return`
		}
	}

	return tx.Commit(ctx)
}

func okAfterCommit(ctx context.Context, p Pool, flag bool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if flag {
		return nil
	}

	return nil
}

func okClosureReturnsAreSeparate(ctx context.Context, p Pool, fn func(Tx) error) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	return fn(tx)
}

func leakInsideClosure(ctx context.Context, p Pool, fn func() error) error {
	return func() error {
		tx, err := p.Begin(ctx)
		if err != nil {
			return err
		}
		_ = tx.Exec(ctx)

		return nil // want `transaction is not finished with Rollback or Commit before return`
	}()
}

func okBeginTx(ctx context.Context, p PoolTx) error {
	tx, err := p.BeginTx(ctx)
	if err != nil {
		return err
	}
	_ = tx.Exec(ctx)

	return tx.Rollback(ctx)
}

func okShadowedTx(ctx context.Context, p Pool) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if tx, err := p.Begin(ctx); err == nil {
		return tx.Commit(ctx)
	}

	return nil
}

package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Periodic jobs run through the asynq scheduler so that they share the worker's queues,
// retries and observability. Every handler is idempotent, so a duplicate enqueue from a
// second worker replica is harmless.
const (
	TypeCreditExpire     = "credit:expire"
	creditExpireInterval = 5 * time.Minute
	creditExpireBatch    = 200
)

type periodicJob struct {
	TaskType string
	Spec     string
	Unique   time.Duration
	Handle   func(ctx context.Context, pool *pgxpool.Pool) error
}

func periodicJobs() []periodicJob {
	return []periodicJob{
		{
			TaskType: TypeCreditExpire,
			Spec:     fmt.Sprintf("@every %s", creditExpireInterval),
			Unique:   creditExpireInterval - 30*time.Second,
			Handle: func(ctx context.Context, pool *pgxpool.Pool) error {
				n, err := expireDueCreditLots(ctx, pool, creditExpireBatch)
				if n > 0 {
					log.Printf("credit lots expired: %d", n)
				}
				return err
			},
		},
	}
}

// registerPeriodicJobs adds the periodic handlers to mux and starts a scheduler that
// enqueues them. The returned function stops the scheduler.
func registerPeriodicJobs(mux *asynq.ServeMux, redisOpt asynq.RedisConnOpt, pool *pgxpool.Pool) (func(), error) {
	scheduler := asynq.NewScheduler(redisOpt, &asynq.SchedulerOpts{Location: time.UTC})
	for _, job := range periodicJobs() {
		job := job
		mux.HandleFunc(job.TaskType, func(ctx context.Context, _ *asynq.Task) error {
			return job.Handle(ctx, pool)
		})
		opts := []asynq.Option{asynq.Queue("default"), asynq.MaxRetry(1)}
		if job.Unique > 0 {
			opts = append(opts, asynq.Unique(job.Unique))
		}
		if _, err := scheduler.Register(job.Spec, asynq.NewTask(job.TaskType, nil), opts...); err != nil {
			return nil, err
		}
	}
	if err := scheduler.Start(); err != nil {
		return nil, err
	}
	return scheduler.Shutdown, nil
}

// expireDueCreditLots closes every credit lot whose expiry has passed. Each lot is closed
// in its own transaction by ledger_close_lot, which clears the unlocked remainder, keeps
// locked credits with their reservations, and writes the expiry transaction.
func expireDueCreditLots(ctx context.Context, pool *pgxpool.Pool, batch int) (int, error) {
	if batch <= 0 {
		batch = creditExpireBatch
	}
	total := 0
	for {
		rows, err := pool.Query(ctx, `
			SELECT id FROM credit_lots
			WHERE status='active' AND expires_at IS NOT NULL AND expires_at <= now()
			ORDER BY expires_at, id LIMIT $1`, batch)
		if err != nil {
			return total, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return total, err
		}
		for _, id := range ids {
			if _, err := pool.Exec(ctx, `SELECT ledger_close_lot($1,'expired','credit_expire','算力过期')`, id); err != nil {
				return total, err
			}
			total++
		}
		if len(ids) < batch {
			return total, nil
		}
	}
}

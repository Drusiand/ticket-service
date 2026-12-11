package account

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/Drusiand/ticket-service/internal/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcPostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

type PostgresContainer struct {
	*tcPostgres.PostgresContainer
	ConnectionString string
}

const initialSnapshot = "init"
const migrateImage = "ticket-service-migrate:test"

func CreatePostgresContainer(ctx context.Context, t *testing.T) (*PostgresContainer, error) {
	t.Helper()

	net, err := network.New(ctx)
	if err != nil {
		return nil, err
	}

	pgContainer, err := tcPostgres.Run(ctx,
		"postgres:19.0-alpine",
		tcPostgres.WithDatabase("test-db"),
		tcPostgres.WithUsername("postgres_user"),
		tcPostgres.WithPassword("postgres_pass"),
		network.WithNetwork([]string{"postgres"}, net),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(5*time.Second)),
	)
	if err != nil {
		return nil, err
	}

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}

	migrateContainer, err := testcontainers.Run(ctx,
		migrateImage,
		network.WithNetwork(nil, net),
		testcontainers.WithEnv(map[string]string{
			"GOOSE_DRIVER":        "postgres",
			"GOOSE_DBSTRING":      "postgres://postgres_user:postgres_pass@postgres:5432/test-db?sslmode=disable",
			"GOOSE_MIGRATION_DIR": "/migrations",
		}),
		testcontainers.WithCmd("up"),
		testcontainers.WithWaitStrategy(wait.ForExit()),
	)
	if err != nil {
		return nil, err
	}
	testcontainers.CleanupContainer(t, migrateContainer)

	state, err := migrateContainer.State(ctx)
	if err != nil {
		return nil, err
	}

	if state.ExitCode != 0 {
		logs, err := migrateContainer.Logs(ctx)
		if err != nil {
			return nil, fmt.Errorf("goose exited with code %d, get logs: %w", state.ExitCode, err)
		}
		defer logs.Close()

		output, err := io.ReadAll(logs)
		if err != nil {
			return nil, fmt.Errorf("goose exited with code %d, read logs: %w", state.ExitCode, err)
		}
		return nil, fmt.Errorf("goose exited with code %d:\n%s", state.ExitCode, output)
	}

	if err := pgContainer.Snapshot(ctx, tcPostgres.WithSnapshotName(initialSnapshot)); err != nil {
		return nil, err
	}

	return &PostgresContainer{
		PostgresContainer: pgContainer,
		ConnectionString:  connStr,
	}, nil
}

type Row struct {
	email    string
	name     string
	passHash string
	roleName *string
}

func GetAccountRows(ctx context.Context, t *testing.T, pool *pgxpool.Pool) ([]Row, error) {
	t.Helper()
	aRows := make([]Row, 0)

	rows, err := pool.Query(ctx, `
	SELECT a.email, a.name, a.password_hash, r.name AS role_name
	FROM account a
	LEFT JOIN account_role ar ON a.id = ar.account_id
	LEFT JOIN role r ON ar.role_id = r.id`)
	if err != nil {
		return nil, err
	}

	for rows.Next() {
		var tmp Row
		err := rows.Scan(&tmp.email, &tmp.name, &tmp.passHash, &tmp.roleName)
		if err != nil {
			return nil, err
		}
		aRows = append(aRows, tmp)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return aRows, nil
}

func TestRepo_RegisterUser(t *testing.T) {
	initCtx, cancel := context.WithTimeout(t.Context(), 1*time.Minute)
	defer cancel()
	pgContainer, err := CreatePostgresContainer(initCtx, t)
	require.NoError(t, err)

	var (
		pool *pgxpool.Pool
		repo *Repository
	)

	setup := func(ctx context.Context, t *testing.T) {
		err := pgContainer.Restore(ctx, tcPostgres.WithSnapshotName(initialSnapshot))
		require.NoError(t, err)

		pool, err = postgres.NewPool(ctx, pgContainer.ConnectionString, 5*time.Second)
		require.NoError(t, err)
		t.Cleanup(pool.Close)

		repo = NewRepository(pool)
	}

	t.Run("test_success", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		setup(ctx, t)

		err := repo.registerUser(ctx, "test_name", "test_email", "pass_hash")

		require.NoError(t, err)

		aRows, err := GetAccountRows(ctx, t, pool)
		require.NoError(t, err)
		require.Len(t, aRows, 1)
		require.Equal(t, aRows[0].name, "test_name")
		require.Equal(t, aRows[0].email, "test_email")
		require.Equal(t, aRows[0].passHash, "pass_hash")
		require.NotNil(t, aRows[0].roleName)
		require.Equal(t, *aRows[0].roleName, "user")
	})

	t.Run("test_fail_duplicate_email", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		setup(ctx, t)

		startCh := make(chan struct{})
		errCh := make(chan error, 2)
		go func() {
			<-startCh
			errCh <- repo.registerUser(ctx, "test_name_1", "exact_same_email", "pass_hash_1")
		}()
		go func() {
			<-startCh
			errCh <- repo.registerUser(ctx, "test_name_2", "exact_same_email", "pass_hash_2")
		}()

		close(startCh)

		errs := []error{<-errCh, <-errCh}
		require.ElementsMatch(t, []error{errEmailExists, nil}, errs)

		aRows, err := GetAccountRows(ctx, t, pool)
		require.NoError(t, err)
		require.Len(t, aRows, 1)
		require.Equal(t, aRows[0].email, "exact_same_email")
		require.NotNil(t, aRows[0].roleName)
		require.Equal(t, *aRows[0].roleName, "user")
	})

	t.Run("test_fail_rollback", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		setup(ctx, t)

		_, err := pool.Exec(ctx, `DELETE FROM role WHERE name = 'user'`)
		require.NoError(t, err)

		err = repo.registerUser(ctx, "test_name_1", "test_email_1", "pass_hash_1")
		require.ErrorIs(t, err, pgx.ErrNoRows)

		accountRows, err := GetAccountRows(ctx, t, pool)
		require.NoError(t, err)
		require.Len(t, accountRows, 0)
	})

	t.Cleanup(func() {
		terminateCtx, terminateCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer terminateCancel()
		if err := pgContainer.Terminate(terminateCtx); err != nil {
			t.Fatalf("failed to terminate pgContainer: %s", err)
		}
	})
}

// Требования к репозиторию регистрации (docs/REQUIREMENTS.md, решения №69 и №76).
//
//   - Репозиторий принимает готовый хеш пароля и роль, выбранную сервисом.
//     Для публичной регистрации сервис выбирает user.
//   - Создание аккаунта и назначение роли выполняются в одной транзакции.
//     Репозиторий управляет транзакцией и сообщает об успехе после COMMIT.
//     Если назначение роли завершилось ошибкой после вставки аккаунта,
//     откат транзакции должен отменить вставку.
//   - Репозиторий возвращает ErrEmailExists при нарушении ограничения
//     уникальности account.email. Код 23505 и имя ограничения проверяются
//     внутри репозитория, где разбирается PgError.
//
// Интеграционные сценарии на отдельной PostgreSQL с миграциями Goose
// (вариант запуска — Testcontainers):
//
//   - Успешная регистрация сохраняет аккаунт и связь с ролью user.
//   - Два одновременных вызова с одним новым email дают один успех
//     и одну ErrEmailExists. В БД остаётся один аккаунт с ролью user.
//   - Ошибка при назначении роли после вставки аккаунта возвращается
//     вызывающему коду. Отдельный запрос после вызова находит 0 аккаунтов
//     с этим email.
package account

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const tableAccount = "account"
const tableAccountRole = "account_role"

const constraintUniqueEmail = "unique_email"

const sqlInsertAccount = `INSERT INTO account(name, email, password_hash) VALUES($1, $2, $3) RETURNING id`
const sqlInsertAccountRole = `INSERT INTO account_role VALUES($1, $2)`
const sqlSelectRoleID = `SELECT id FROM role WHERE name = $1`

const psqlUniqueViolation = "23505"

var errEmailExists = errors.New("email already exists")
var errAccountRoleExists = errors.New("bind account-role already exists")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Register(ctx context.Context, name, email, passHash string, role Role) error {
	switch role {
	case RoleUser:
		return r.registerUser(ctx, name, email, passHash)
	case RoleAdmin, RoleController:
		return fmt.Errorf("not implemented for role %s", role)
	default:
		return fmt.Errorf("usupported role: %s", role)
	}
}

func (r *Repository) registerUser(ctx context.Context, name, email, passHash string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var userId int
	err = tx.QueryRow(ctx, sqlInsertAccount, name, email, passHash).Scan(&userId)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == psqlUniqueViolation && pgErr.TableName == tableAccount && pgErr.ConstraintName == constraintUniqueEmail {
				return errEmailExists
			}
		}
		return err
	}

	var roleId int
	err = tx.QueryRow(ctx, sqlSelectRoleID, RoleUser).Scan(&roleId)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, sqlInsertAccountRole, userId, roleId)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == psqlUniqueViolation && pgErr.TableName == tableAccountRole {
				return errAccountRoleExists
			}
		}
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	return nil
}

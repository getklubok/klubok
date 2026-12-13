package user

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"klubok/internal/application/service/mailer"
	"klubok/internal/application/service/user/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

var errDB = errors.New("db error")

// testNow — фиксированное время nowFunc в тестах сервиса.
var testNow = time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // it's ok

// constID возвращает генератор, всегда отдающий id.
func constID(id string) func() string {
	return func() string { return id }
}

// fixedGen возвращает стаб генератора случайной строки: отдаёт value и требует,
// чтобы прод запросил ровно len(value) символов.
func fixedGen(t *testing.T, value string) func(int) string {
	t.Helper()

	return func(l int) string {
		require.Equal(t, len(value), l)

		return value
	}
}

func TestService_Register(t *testing.T) {
	tests := []struct {
		name       string
		wantEmails int
		unbuffered bool
		user       domain.User
		ip         domain.IP
		masker     domain.IPMasker
		svc        func(t *testing.T, emailCh chan mailer.EmailTask) *Service
		want       domain.User
		wantErr    error
	}{
		{
			wantEmails: 0,
			unbuffered: true,
			name:       "Email channel without buffer and reader - email dropped",
			user: domain.User{
				Email:    "test@example.com",
				Username: "testuser",
			},
			ip: "127.0.0.1",
			svc: func(t *testing.T, emailCh chan mailer.EmailTask) *Service {
				t.Helper()
				q := mocks.NewQuerierMock(t)
				dbUC := mocks.NewDBUseCaseMock(t)

				q.EXPECT().
					UserFindByEmail(mock.Anything, "test@example.com").
					Return(sqlc.User{}, sql.ErrNoRows)

				activateCode := "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx"
				dbUC.EXPECT().
					UserCreate(mock.Anything, sqlc.UserCreateParams{
						ID:           "generated-id",
						Email:        "test@example.com",
						Username:     "testuser",
						ActivateCode: &activateCode,
					}, sqlc.PrivacyLogCreateParams{
						UserID:         "generated-id",
						Ip:             "127.0.0.1",
						PrivacyVersion: privacyVersion,
					}).
					Return(sqlc.User{
						ID:        "generated-id",
						Email:     "test@example.com",
						Username:  "testuser",
						CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
						UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier:        q,
					dbUseCase:      dbUC,
					emailCh:        emailCh,
					log:            zapctx.NewLogger(zap.NewNop()),
					nowFunc:        func() time.Time { return testNow },
					idFunc:         constID("generated-id"),
					randLetterFunc: fixedGen(t, "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx"),
				}
			},
			want: domain.User{
				ID:        "generated-id",
				Email:     "test@example.com",
				Username:  "testuser",
				CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
		{
			wantEmails: 1,
			name:       "Masking enabled - truncated IP in privacy log params",
			user: domain.User{
				Email:    "test@example.com",
				Username: "testuser",
			},
			ip:     "1.2.3.4",
			masker: domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			svc: func(t *testing.T, emailCh chan mailer.EmailTask) *Service {
				t.Helper()
				q := mocks.NewQuerierMock(t)
				dbUC := mocks.NewDBUseCaseMock(t)

				q.EXPECT().
					UserFindByEmail(mock.Anything, "test@example.com").
					Return(sqlc.User{}, sql.ErrNoRows)

				dbUC.EXPECT().
					UserCreate(mock.Anything, mock.Anything, sqlc.PrivacyLogCreateParams{
						UserID:         "generated-id",
						Ip:             "1.2.3.x",
						PrivacyVersion: privacyVersion,
					}).
					Return(sqlc.User{
						ID:        "generated-id",
						Email:     "test@example.com",
						Username:  "testuser",
						CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
						UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier:        q,
					dbUseCase:      dbUC,
					emailCh:        emailCh,
					log:            zapctx.NewLogger(zap.NewNop()),
					nowFunc:        func() time.Time { return testNow },
					idFunc:         constID("generated-id"),
					randLetterFunc: fixedGen(t, "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx"),
				}
			},
			want: domain.User{
				ID:        "generated-id",
				Email:     "test@example.com",
				Username:  "testuser",
				CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
		{
			wantEmails: 1,
			name:       "Masking disabled - full IP in privacy log params",
			user: domain.User{
				Email:    "test@example.com",
				Username: "testuser",
			},
			ip:     "1.2.3.4",
			masker: domain.IPMasker{Enabled: false, V4Octets: 3, V6Octets: 7},
			svc: func(t *testing.T, emailCh chan mailer.EmailTask) *Service {
				t.Helper()
				q := mocks.NewQuerierMock(t)
				dbUC := mocks.NewDBUseCaseMock(t)

				q.EXPECT().
					UserFindByEmail(mock.Anything, "test@example.com").
					Return(sqlc.User{}, sql.ErrNoRows)

				dbUC.EXPECT().
					UserCreate(mock.Anything, mock.Anything, sqlc.PrivacyLogCreateParams{
						UserID:         "generated-id",
						Ip:             "1.2.3.4",
						PrivacyVersion: privacyVersion,
					}).
					Return(sqlc.User{
						ID:        "generated-id",
						Email:     "test@example.com",
						Username:  "testuser",
						CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
						UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier:        q,
					dbUseCase:      dbUC,
					emailCh:        emailCh,
					log:            zapctx.NewLogger(zap.NewNop()),
					nowFunc:        func() time.Time { return testNow },
					idFunc:         constID("generated-id"),
					randLetterFunc: fixedGen(t, "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx"),
				}
			},
			want: domain.User{
				ID:        "generated-id",
				Email:     "test@example.com",
				Username:  "testuser",
				CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
		{
			wantEmails: 1,
			name:       "Masking enabled - masked IPv6 with port in privacy log params",
			user: domain.User{
				Email:    "test@example.com",
				Username: "testuser",
			},
			ip:     "[2001:db8:85a3:0:0:8a2e:370:7334]:443",
			masker: domain.IPMasker{Enabled: true, V4Octets: 3, V6Octets: 7},
			svc: func(t *testing.T, emailCh chan mailer.EmailTask) *Service {
				t.Helper()
				q := mocks.NewQuerierMock(t)
				dbUC := mocks.NewDBUseCaseMock(t)

				q.EXPECT().
					UserFindByEmail(mock.Anything, "test@example.com").
					Return(sqlc.User{}, sql.ErrNoRows)

				dbUC.EXPECT().
					UserCreate(mock.Anything, mock.Anything, sqlc.PrivacyLogCreateParams{
						UserID:         "generated-id",
						Ip:             "2001:db8:85a3:0:0:8a2e:370:x",
						PrivacyVersion: privacyVersion,
					}).
					Return(sqlc.User{
						ID:        "generated-id",
						Email:     "test@example.com",
						Username:  "testuser",
						CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
						UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
					}, nil)

				return &Service{
					querier:        q,
					dbUseCase:      dbUC,
					emailCh:        emailCh,
					log:            zapctx.NewLogger(zap.NewNop()),
					nowFunc:        func() time.Time { return testNow },
					idFunc:         constID("generated-id"),
					randLetterFunc: fixedGen(t, "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx"),
				}
			},
			want: domain.User{
				ID:        "generated-id",
				Email:     "test@example.com",
				Username:  "testuser",
				CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
	}
	// Канал создаётся в подтесте и передаётся фабрике аргументом.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			emailCh := make(chan mailer.EmailTask, 1)
			if tt.unbuffered {
				emailCh = make(chan mailer.EmailTask)
			}
			svc := tt.svc(t, emailCh)
			svc.ipMasker = tt.masker // zero value: disabled
			got, err := svc.Register(context.Background(), tt.user, tt.ip)
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)

			// Письмо ставится в очередь синхронно, до возврата из Register.
			tasks := drainEmails(emailCh)
			require.Len(t, tasks, tt.wantEmails)
			if len(tasks) == 1 {
				assert.Equal(t, []string{"test@example.com"}, tasks[0].Recipients)
				assert.Equal(t, "Успешная регистрация", tasks[0].Subject)
				assert.Equal(t, mailer.TemplateRegisterSuccess, tasks[0].Template)
				assert.Equal(t, "auto", tasks[0].Data["sysAppURL"])
				assert.Equal(t, domain.UserID("generated-id"), tasks[0].Data["userID"])
				assert.Equal(t, "generated-codexxxxxxxxxxxxxxxxxxxxxxxxxx", tasks[0].Data["activateCode"])
			}
		})
	}
}

// drainEmails без блокировки вычитывает всё, что накопилось в канале писем.
func drainEmails(emailCh <-chan mailer.EmailTask) []mailer.EmailTask {
	var tasks []mailer.EmailTask

	for drained := false; !drained; {
		select {
		case task := <-emailCh:
			tasks = append(tasks, task)
		default:
			drained = true
		}
	}

	return tasks
}

func TestService_GenerateFakeEmail(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{name: "Plain id", id: "abc123"},
		{name: "Id with spaces kept", id: "a b c"},
		{name: "Empty id", id: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Service{fakeIDFunc: func() string { return tt.id }}
			got := s.generateFakeEmail()

			// Независимое свойство: адрес начинается с id и имеет ровно один разделитель домена.
			assert.True(t, strings.HasPrefix(got, tt.id))
			assert.Equal(t, 1, strings.Count(got, "@"))
		})
	}
}

func TestService_GenerateFakeNickname(t *testing.T) {
	tests := []struct {
		name   string
		word   string
		digits string
		want   string
	}{
		{name: "Lowercase word", word: "Apple", digits: "1234", want: "apple1234"},
		{name: "Spaces removed", word: "Red Fox", digits: "0000", want: "redfox0000"},
		{name: "Multiple spaces", word: "  Green   Grape ", digits: "7777", want: "greengrape7777"},
		{name: "Already lower", word: "banana", digits: "9999", want: "banana9999"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Service{
				fakeWordFunc:  func() string { return tt.word },
				fakeDigitFunc: func(_ uint) string { return tt.digits },
			}
			assert.Equal(t, tt.want, s.generateFakeNickname())
		})
	}
}

// newCreateFakeService строит Service для тестов CreateFake: фиксированные
// генераторы слов/цифр позволяют детерминированно предсказывать email и
// nickname каждой попытки.
func newCreateFakeService(t *testing.T, db DBUseCase, sess SessionService) *Service {
	t.Helper()
	return &Service{
		dbUseCase:      db,
		sessionService: sess,
		ipMasker:       domain.IPMasker{},
		log:            zapctx.NewLogger(zap.NewNop()),
		idFunc:         constID("user-id"),
		randLetterFunc: fixedGen(t, "generated-cookie-idxxxxxxxxxxx"),
		fakeIDFunc:     constID("fake-id"),
		fakeWordFunc:   constID("Apple"),
		fakeDigitFunc:  func(l uint) string { return "1234" },
		nowFunc:        func() time.Time { return testNow },
	}
}

// newCreateFakeRetryService строит Service для тестов ретрая CreateFake:
// генераторы при каждом вызове возвращают новые значения, чтобы первая и
// повторная попытки различались по email/nickname.
func newCreateFakeRetryService(t *testing.T, db DBUseCase, sess SessionService) *Service {
	t.Helper()

	makeGen := func(first, second string) func() string {
		n := 0
		return func() string {
			n++
			if n == 1 {
				return first
			}
			return second
		}
	}

	digitN := 0

	return &Service{
		dbUseCase:      db,
		sessionService: sess,
		ipMasker:       domain.IPMasker{},
		log:            zapctx.NewLogger(zap.NewNop()),
		idFunc:         constID("user-id"),
		randLetterFunc: fixedGen(t, "generated-cookie-idxxxxxxxxxxx"),
		fakeIDFunc:     makeGen("fake-id", "fake-id-2"),
		fakeWordFunc:   makeGen("Apple", "Banana"),
		fakeDigitFunc: func(_ uint) string {
			digitN++
			if digitN == 1 {
				return "1234"
			}
			return "2345"
		},
		nowFunc: func() time.Time { return testNow },
	}
}

func TestService_CreateFake(t *testing.T) {
	tests := []struct {
		name    string
		svc     func(t *testing.T) *Service
		want    domain.User
		wantErr error
	}{
		{
			name: "Retry once on ErrUserAlreadyExists",
			svc: func(t *testing.T) *Service {
				t.Helper()
				db := mocks.NewDBUseCaseMock(t)
				sess := mocks.NewSessionServiceMock(t)

				db.EXPECT().
					UserCreate(mock.Anything, sqlc.UserCreateParams{
						ID:       "user-id",
						Email:    "fake-id@localhost.tld",
						Username: "apple1234",
						IsFake:   true,
					}, mock.Anything).
					Return(sqlc.User{}, domain.ErrUserAlreadyExists)

				db.EXPECT().
					UserCreate(mock.Anything, sqlc.UserCreateParams{
						ID:       "user-id",
						Email:    "fake-id-2@localhost.tld",
						Username: "banana2345",
						IsFake:   true,
					}, mock.Anything).
					Return(sqlc.User{
						ID:        "user-id",
						Email:     "fake-id-2@localhost.tld",
						Username:  "banana2345",
						CreatedAt: time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						UpdatedAt: time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
						IsFake:    true,
					}, nil)

				sess.EXPECT().
					Create(mock.Anything, mock.Anything).
					Return(domain.Session{}, nil)

				return newCreateFakeRetryService(t, db, sess)
			},
			want: domain.User{
				ID:        domain.UserID("user-id"),
				Email:     "fake-id-2@localhost.tld",
				Username:  "banana2345",
				CreatedAt: time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
				UpdatedAt: time.Date(2024, 12, 18, 14, 0, 0, 0, time.UTC),
				IsFake:    true,
			},
		},
		{
			name: "Second attempt fails, error returned",
			svc: func(t *testing.T) *Service {
				t.Helper()
				db := mocks.NewDBUseCaseMock(t)
				sess := mocks.NewSessionServiceMock(t)

				db.EXPECT().
					UserCreate(mock.Anything, mock.Anything, mock.Anything).
					Return(sqlc.User{}, domain.ErrUserAlreadyExists)
				db.EXPECT().
					UserCreate(mock.Anything, mock.Anything, mock.Anything).
					Return(sqlc.User{}, domain.ErrUserAlreadyExists)

				return newCreateFakeService(t, db, sess)
			},
			wantErr: errors.New("create fake user: create user: user already exists"),
		},
		{
			name: "Non-unique create error is not retried",
			svc: func(t *testing.T) *Service {
				t.Helper()
				db := mocks.NewDBUseCaseMock(t)
				sess := mocks.NewSessionServiceMock(t)

				db.EXPECT().
					UserCreate(mock.Anything, mock.Anything, mock.Anything).
					Return(sqlc.User{}, errDB)

				return newCreateFakeService(t, db, sess)
			},
			wantErr: errors.New("create fake user: create user: db error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := tt.svc(t)
			got, _, err := svc.CreateFake(context.Background(), "0.0.0.0")
			if tt.wantErr != nil {
				assert.EqualError(t, err, tt.wantErr.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func FuzzGenerateFakeNickname(f *testing.F) {
	f.Add("Apple")
	f.Add("Red Fox")
	f.Add("  Green   Grape ")
	f.Add("")

	f.Fuzz(func(t *testing.T, word string) {
		s := &Service{
			fakeWordFunc:  func() string { return word },
			fakeDigitFunc: func(_ uint) string { return "1234" },
		}
		got := s.generateFakeNickname()

		if strings.Contains(got, " ") {
			t.Fatalf("nickname contains spaces: %q", got)
		}
		if got == "" {
			t.Fatalf("nickname is empty")
		}
		if !strings.HasSuffix(got, "1234") {
			t.Fatalf("nickname missing digit suffix: %q", got)
		}
		if got != strings.ToLower(got) {
			t.Fatalf("nickname not lowercased: %q", got)
		}
	})
}

func FuzzGenerateFakeEmail(f *testing.F) {
	f.Add("abc123")
	f.Add("user-id-42")
	f.Add("")

	f.Fuzz(func(t *testing.T, id string) {
		if strings.Contains(id, "@") {
			// faker.ID — ULID: @ в id не встречается, такой вход вне контракта функции.
			t.Skip()
		}

		s := &Service{fakeIDFunc: func() string { return id }}
		got := s.generateFakeEmail()

		if !strings.HasPrefix(got, id) {
			t.Fatalf("email does not start with id %q: %q", id, got)
		}
		if strings.Count(got, "@") != 1 {
			t.Fatalf("email must contain exactly one @: %q", got)
		}
	})
}

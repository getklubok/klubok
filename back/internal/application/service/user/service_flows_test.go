package user

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/mailer"
	"klubok/internal/application/service/user/mocks"
	"klubok/internal/application/zapctx"
	"klubok/internal/db/sqlc"
	"klubok/internal/domain"
)

const testCookieID = "generated-cookie-idxxxxxxxxxxx"

func TestService_DurationConstants(t *testing.T) {
	tests := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{name: "auth code expires", got: authCodeExpires, want: time.Hour},
		{name: "auth code resend interval", got: authCodeResendInterval, want: 60 * time.Second},
		{name: "activate code expires", got: activateCodeExpires, want: 7 * 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got)
		})
	}
}

func newFlowService(t *testing.T, q Querier, sess SessionService) *Service {
	t.Helper()

	return &Service{
		querier:        q,
		sessionService: sess,
		emailCh:        make(chan mailer.EmailTask, 4),
		ipMasker:       domain.IPMasker{},
		log:            zapctx.NewLogger(zap.NewNop()),
		nowFunc:        func() time.Time { return testNow },
		idFunc:         constID("generated-id"),
		randLetterFunc: fixedGen(t, testCookieID),
		randDigitFunc:  fixedGen(t, "123456"),
	}
}

func TestService_Register_FindError(t *testing.T) {
	q := mocks.NewQuerierMock(t)
	q.EXPECT().
		UserFindByEmail(mock.Anything, "bob@example.com").
		Return(sqlc.User{}, errDB)

	svc := newFlowService(t, q, mocks.NewSessionServiceMock(t))
	_, err := svc.Register(context.Background(), domain.User{Email: "bob@example.com", Username: "bob"}, "0.0.0.0")
	require.ErrorIs(t, err, errDB)
	assert.Contains(t, err.Error(), "find user by email")
}

func TestService_Activate(t *testing.T) {
	activateCode := "activate-code"
	otherCode := "other-code"

	tests := []struct {
		name    string
		code    string
		setup   func(t *testSetup)
		wantErr error
	}{
		{
			name: "Success creates session and cancels activate code",
			code: activateCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
				s.q.EXPECT().
					UserFindByID(mock.Anything, "user-1").
					Return(sqlc.User{ID: "user-1", ActivateCode: &activateCode}, nil)
				s.sess.EXPECT().
					Create(mock.Anything, domain.Session{
						ID:        "generated-id",
						CookieID:  testCookieID,
						UserID:    "user-1",
						CheckedAt: testNow,
					}).
					Return(domain.Session{}, nil)
				s.q.EXPECT().
					UserCancelActivateCode(mock.Anything, "user-1").
					Return(nil)
			},
		},
		{
			name: "Nil activate code is not found",
			code: activateCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
				s.q.EXPECT().
					UserFindByID(mock.Anything, "user-1").
					Return(sqlc.User{ID: "user-1"}, nil)
			},
			wantErr: domain.ErrUserNotFound,
		},
		{
			name: "Wrong activate code is not found",
			code: otherCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
				s.q.EXPECT().
					UserFindByID(mock.Anything, "user-1").
					Return(sqlc.User{ID: "user-1", ActivateCode: &activateCode}, nil)
			},
			wantErr: domain.ErrUserNotFound,
		},
		{
			name: "Cancel not activated error stops activation",
			code: activateCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Find by id error is wrapped",
			code: activateCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
				s.q.EXPECT().
					UserFindByID(mock.Anything, "user-1").
					Return(sqlc.User{}, sql.ErrNoRows)
			},
			wantErr: domain.ErrUserNotFound,
		},
		{
			name: "Session create error is wrapped",
			code: activateCode,
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
				s.q.EXPECT().
					UserFindByID(mock.Anything, "user-1").
					Return(sqlc.User{ID: "user-1", ActivateCode: &activateCode}, nil)
				s.sess.EXPECT().
					Create(mock.Anything, mock.Anything).
					Return(domain.Session{}, errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)

			got, err := newFlowService(t, s.q, s.sess).Activate(context.Background(), "user-1", tt.code)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, domain.CookieID(testCookieID), got)
		})
	}
}

func TestService_Activate_CancelCodeErrorLogged(t *testing.T) {
	activateCode := "activate-code"
	core, logs := observer.New(zapcore.ErrorLevel)
	q := mocks.NewQuerierMock(t)
	sess := mocks.NewSessionServiceMock(t)

	q.EXPECT().
		UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
		Return(nil)
	q.EXPECT().
		UserFindByID(mock.Anything, "user-1").
		Return(sqlc.User{ID: "user-1", ActivateCode: &activateCode}, nil)
	sess.EXPECT().
		Create(mock.Anything, mock.Anything).
		Return(domain.Session{}, nil)
	q.EXPECT().
		UserCancelActivateCode(mock.Anything, "user-1").
		Return(errDB)

	svc := newFlowService(t, q, sess)
	svc.log = zapctx.NewLogger(zap.New(core))

	got, err := svc.Activate(context.Background(), "user-1", activateCode)
	require.NoError(t, err)
	assert.Equal(t, domain.CookieID(testCookieID), got)
	assert.Equal(t, 1, logs.FilterMessage("Failed to cancel activate code").Len())
}

type testSetup struct {
	q    *mocks.QuerierMock
	sess *mocks.SessionServiceMock
}

func newTestSetup(t *testing.T) *testSetup {
	t.Helper()

	return &testSetup{
		q:    mocks.NewQuerierMock(t),
		sess: mocks.NewSessionServiceMock(t),
	}
}

func TestService_Login(t *testing.T) {
	activated := sqlc.User{
		ID:    "user-1",
		Email: "bob@example.com",
	}
	notActivatedCode := "activate-code"
	notActivated := sqlc.User{
		ID:           "user-1",
		Email:        "bob@example.com",
		ActivateCode: &notActivatedCode,
	}

	tests := []struct {
		name       string
		setup      func(s *testSetup)
		wantEmails int
		wantErr    error
		tooMany    bool
		notActive  bool
	}{
		{
			name: "Success upserts code and enqueues email",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(activated, nil)
				s.q.EXPECT().
					AuthCodeUpsert(mock.Anything, sqlc.AuthCodeUpsertParams{
						ID:            "generated-id",
						UserID:        "user-1",
						UserEmail:     "bob@example.com",
						Code:          "123456",
						CreatedBefore: testNow.Add(-60 * time.Second),
					}).
					Return(int64(1), nil)
			},
			wantEmails: 1,
		},
		{
			name: "Resend too soon returns too many requests and no email",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(activated, nil)
				s.q.EXPECT().
					AuthCodeUpsert(mock.Anything, mock.Anything).
					Return(int64(0), nil)
			},
			wantEmails: 0,
			tooMany:    true,
		},
		{
			name: "Not activated user is rejected",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(notActivated, nil)
			},
			notActive: true,
		},
		{
			name: "Find by email error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(sqlc.User{}, errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Upsert error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(activated, nil)
				s.q.EXPECT().
					AuthCodeUpsert(mock.Anything, mock.Anything).
					Return(int64(0), errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)
			emailCh := make(chan mailer.EmailTask, 4)
			svc := newFlowService(t, s.q, s.sess)
			svc.emailCh = emailCh

			err := svc.Login(context.Background(), "bob@example.com")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			if tt.tooMany {
				require.Error(t, err)
				assert.True(t, domain.IsTooManyRequestsError(err))

				return
			}
			if tt.notActive {
				require.Error(t, err)
				assert.True(t, domain.IsFailedPreconditionError(err))

				return
			}

			require.NoError(t, err)
			tasks := drainEmails(emailCh)
			require.Len(t, tasks, tt.wantEmails)
			if tt.wantEmails == 1 {
				assert.Equal(t, []string{"bob@example.com"}, tasks[0].Recipients)
				assert.Equal(t, mailer.TemplateAuthCode, tasks[0].Template)
				assert.Equal(t, "123456", tasks[0].Data["code"])
				assert.Equal(t, authCodeExpiresText, tasks[0].Data["timeString"])
			}
		})
	}
}

func TestService_LoginVerify(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(s *testSetup)
		wantErr  error
		wantCode domain.CookieID
	}{
		{
			name: "Success deletes auth code and creates session",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(nil)
				s.q.EXPECT().
					AuthCodeFind(mock.Anything, "bob@example.com", "123456").
					Return(sqlc.AuthCode{ID: "code-id", UserID: "user-1"}, nil)
				s.sess.EXPECT().
					Create(mock.Anything, domain.Session{
						ID:        "generated-id",
						CookieID:  testCookieID,
						UserID:    "user-1",
						CheckedAt: testNow,
					}).
					Return(domain.Session{}, nil)
				s.q.EXPECT().
					AuthCodeDelete(mock.Anything, "code-id").
					Return(nil)
			},
			wantCode: testCookieID,
		},
		{
			name: "Unknown code returns not found",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(nil)
				s.q.EXPECT().
					AuthCodeFind(mock.Anything, "bob@example.com", "123456").
					Return(sqlc.AuthCode{}, sql.ErrNoRows)
			},
			wantErr: domain.ErrAuthCodeNotFound,
		},
		{
			name: "Cancel old codes error stops verification",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Find error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(nil)
				s.q.EXPECT().
					AuthCodeFind(mock.Anything, "bob@example.com", "123456").
					Return(sqlc.AuthCode{}, errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Session create error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(nil)
				s.q.EXPECT().
					AuthCodeFind(mock.Anything, "bob@example.com", "123456").
					Return(sqlc.AuthCode{ID: "code-id", UserID: "user-1"}, nil)
				s.sess.EXPECT().
					Create(mock.Anything, mock.Anything).
					Return(domain.Session{}, errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)

			got, err := newFlowService(t, s.q, s.sess).LoginVerify(context.Background(), "bob@example.com", "123456")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantCode, got)
		})
	}
}

func TestService_LoginVerify_DeleteErrorLogged(t *testing.T) {
	core, logs := observer.New(zapcore.ErrorLevel)
	q := mocks.NewQuerierMock(t)
	sess := mocks.NewSessionServiceMock(t)

	q.EXPECT().
		AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
		Return(nil)
	q.EXPECT().
		AuthCodeFind(mock.Anything, "bob@example.com", "123456").
		Return(sqlc.AuthCode{ID: "code-id", UserID: "user-1"}, nil)
	sess.EXPECT().
		Create(mock.Anything, mock.Anything).
		Return(domain.Session{}, nil)
	q.EXPECT().
		AuthCodeDelete(mock.Anything, "code-id").
		Return(errDB)

	svc := newFlowService(t, q, sess)
	svc.log = zapctx.NewLogger(zap.New(core))

	got, err := svc.LoginVerify(context.Background(), "bob@example.com", "123456")
	require.NoError(t, err)
	assert.Equal(t, domain.CookieID(testCookieID), got)
	assert.Equal(t, 1, logs.FilterMessage("Failed to delete auth code").Len())
}

func TestService_CancelOutdated(t *testing.T) {
	tests := []struct {
		name    string
		call    func(*Service, context.Context) error
		setup   func(s *testSetup)
		wantErr error
	}{
		{
			name: "Cancel old auth codes success",
			call: func(s *Service, ctx context.Context) error { return s.CancelOldAuthCodes(ctx) },
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(nil)
			},
		},
		{
			name: "Cancel old auth codes error",
			call: func(s *Service, ctx context.Context) error { return s.CancelOldAuthCodes(ctx) },
			setup: func(s *testSetup) {
				s.q.EXPECT().
					AuthCodeCancelOld(mock.Anything, testNow.Add(-time.Hour)).
					Return(errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Cancel not activated success",
			call: func(s *Service, ctx context.Context) error { return s.CancelNotActivated(ctx) },
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(nil)
			},
		},
		{
			name: "Cancel not activated error",
			call: func(s *Service, ctx context.Context) error { return s.CancelNotActivated(ctx) },
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserDeleteNotActivated(mock.Anything, testNow.Add(-7*24*time.Hour)).
					Return(errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)
			err := tt.call(newFlowService(t, s.q, s.sess), context.Background())
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
		})
	}
}

func TestService_DevLogin(t *testing.T) {
	activated := sqlc.User{ID: "user-1", Email: "bob@example.com", Username: "bob"}
	code := "activate-code"
	notActivated := sqlc.User{ID: "user-1", Email: "bob@example.com", ActivateCode: &code}

	tests := []struct {
		name       string
		setup      func(s *testSetup)
		wantErr    error
		notActive  bool
		wantCookie domain.CookieID
	}{
		{
			name: "Success creates session and returns user",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(activated, nil)
				s.sess.EXPECT().
					Create(mock.Anything, domain.Session{
						ID:        "generated-id",
						CookieID:  testCookieID,
						UserID:    "user-1",
						CheckedAt: testNow,
					}).
					Return(domain.Session{}, nil)
			},
			wantCookie: testCookieID,
		},
		{
			name: "Not activated user is rejected",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(notActivated, nil)
			},
			notActive: true,
		},
		{
			name: "Find error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(sqlc.User{}, errDB)
			},
			wantErr: errDB,
		},
		{
			name: "Session create error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByEmail(mock.Anything, "bob@example.com").
					Return(activated, nil)
				s.sess.EXPECT().
					Create(mock.Anything, mock.Anything).
					Return(domain.Session{}, errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)

			user, cookie, err := newFlowService(t, s.q, s.sess).DevLogin(context.Background(), "bob@example.com")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			if tt.notActive {
				require.Error(t, err)
				assert.True(t, domain.IsFailedPreconditionError(err))

				return
			}

			require.NoError(t, err)
			assert.Equal(t, userToDomain(activated), user)
			assert.Equal(t, tt.wantCookie, cookie)
		})
	}
}

func TestService_Update(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(s *testSetup)
		want    domain.User
		wantErr error
	}{
		{
			name: "Success updates user",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserUpdate(mock.Anything, sqlc.UserUpdateParams{
						ID:       "user-1",
						Email:    "new@example.com",
						Username: "newname",
					}).
					Return(sqlc.User{
						ID:       "user-1",
						Email:    "new@example.com",
						Username: "newname",
					}, nil)
			},
			want: domain.User{
				ID:       "user-1",
				Email:    "new@example.com",
				Username: "newname",
			},
		},
		{
			name: "Update error is wrapped",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserUpdate(mock.Anything, mock.Anything).
					Return(sqlc.User{}, errDB)
			},
			wantErr: errDB,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)

			got, err := newFlowService(t, s.q, s.sess).Update(context.Background(), domain.User{
				ID:       "user-1",
				Email:    "new@example.com",
				Username: "newname",
			})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestService_FindByName(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(s *testSetup)
		want    *domain.User
		wantErr error
	}{
		{
			name: "Success returns user",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByName(mock.Anything, "bob").
					Return(sqlc.User{ID: "user-1", Username: "bob"}, nil)
			},
			want: &domain.User{ID: "user-1", Username: "bob"},
		},
		{
			name: "Not found returns domain error",
			setup: func(s *testSetup) {
				s.q.EXPECT().
					UserFindByName(mock.Anything, "bob").
					Return(sqlc.User{}, sql.ErrNoRows)
			},
			wantErr: domain.ErrUserNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestSetup(t)
			tt.setup(s)

			got, err := newFlowService(t, s.q, s.sess).FindByName(context.Background(), "bob")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIsSSOUsernameChar(t *testing.T) {
	tests := []struct {
		name string
		r    rune
		want bool
	}{
		{name: "lower a", r: 'a', want: true},
		{name: "lower z", r: 'z', want: true},
		{name: "digit 0", r: '0', want: true},
		{name: "digit 9", r: '9', want: true},
		{name: "before a", r: '`', want: false},
		{name: "after z", r: '{', want: false},
		{name: "before 0", r: '/', want: false},
		{name: "after 9", r: ':', want: false},
		{name: "upper A", r: 'A', want: false},
		{name: "upper Z", r: 'Z', want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isSSOUsernameChar(tt.r))
		})
	}
}

func TestRandomFakeWord(t *testing.T) {
	for range 100 {
		word := randomFakeWord()
		assert.NotEmpty(t, word)
	}
}

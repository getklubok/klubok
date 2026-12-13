package mailer

import (
	"context"
	"os"
	"path"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	mail "github.com/wneessen/go-mail"

	"klubok/internal/application/service/mailer/mocks"
)

func TestMailer_Send(t *testing.T) {
	ctx := t.Context()

	tests := []struct {
		name       string
		recipients []string
		subject    string
		tpl        Template
		content    map[string]any
		wantTo     []string
		wantBody   []string
	}{
		{
			name:       "send mail with system data merged into the template",
			recipients: []string{"test@domain.tld"},
			subject:    "Registration",
			tpl:        TemplateRegisterSuccess,
			content: map[string]any{
				"userID":       "user-1",
				"activateCode": "123456",
				"timeString":   "5 минут",
			},
			wantTo:   []string{"<test@domain.tld>"},
			wantBody: []string{"https://app.example.com/#/activate/user-1/123456"},
		},
		{
			name:       "nil data is allowed when system data is set",
			recipients: []string{"one@domain.tld", "two@domain.tld"},
			subject:    "Auth code",
			tpl:        TemplateAuthCode,
			content:    nil,
			wantTo:     []string{"<one@domain.tld>", "<two@domain.tld>"},
			wantBody:   []string{"cid:logo.png"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := mocks.NewMailClientMock(t)
			client.EXPECT().
				DialAndSendWithContext(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, messages ...*mail.Msg) error {
					require.Len(t, messages, 1)

					msg := messages[0]

					assert.Equal(t, []string{`"MyApp" <no-reply@domain.tld>`}, msg.GetFromString())
					assert.Equal(t, tt.wantTo, msg.GetToString())
					assert.Equal(t, []string{tt.subject}, msg.GetGenHeader(mail.HeaderSubject))

					body, err := msg.GetParts()[0].GetContent()
					require.NoError(t, err)
					for _, want := range tt.wantBody {
						assert.Contains(t, string(body), want)
					}

					// Логотип вложен в письмо под тем же Content-ID, на который ссылается cid в теле.
					embeds := msg.GetEmbeds()
					require.Len(t, embeds, 1)
					assert.Equal(t, "logo.png", embeds[0].Name)
					assert.Equal(t, "image/png", string(embeds[0].ContentType))
					assert.Equal(t, []string{"logo.png"}, embeds[0].Header.Values(mail.HeaderContentID.String()))

					return nil
				})

			service := &Mailer{
				from:   "MyApp <no-reply@domain.tld>",
				client: client,
				sysData: map[string]any{
					"sysAppURL": "https://app.example.com",
				},
			}

			err := service.Send(ctx, tt.recipients, tt.subject, tt.tpl, tt.content)
			assert.NoError(t, err)
			// Системные поля не должны попасть в карту вызывающего кода.
			assert.NotContains(t, tt.content, "sysAppURL")
		})
	}
}

func Test_getTemplate(t *testing.T) {
	tests := []struct {
		name string
		tpl  Template
		data map[string]any
		want []string
	}{
		{
			name: "auth code template",
			tpl:  TemplateAuthCode,
			data: map[string]any{
				"code":       "123456",
				"timeString": "5 минут",
			},
			want: []string{"123456", "5 минут"},
		},
		{
			name: "successful registration template",
			tpl:  TemplateRegisterSuccess,
			data: map[string]any{
				"sysAppURL":    "https://app.example.com",
				"userID":       "user-1",
				"activateCode": "code-1",
				"timeString":   "7 дней",
			},
			want: []string{"https://app.example.com/#/activate/user-1/code-1", "7 дней"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getTemplate(tt.tpl)
			require.NoError(t, err)

			// Имена шаблонов берём из самого парсера, а не повторяем вызов ParseFS.
			defined := got.DefinedTemplates()
			assert.Contains(t, defined, strconv.Quote(LayoutBaseFilename))
			assert.Contains(t, defined, strconv.Quote(path.Base(tt.tpl.String())))
			assert.Contains(t, defined, strconv.Quote("content"))

			content, err := assembleContent(got, tt.data)
			require.NoError(t, err)
			for _, want := range tt.want {
				assert.Contains(t, content, want)
			}
		})
	}
}

func Test_assembleMessage(t *testing.T) {
	type args struct {
		from       string
		recipients []string
		subject    string
	}
	type result struct {
		from  []string
		to    []string
		fname string
	}
	tests := []struct {
		name string
		htpl Template
		data map[string]any
		args args
		want result
	}{
		{
			name: "assemble message: auth code template",
			htpl: TemplateAuthCode,
			data: map[string]any{
				"code":       "123456",
				"timeString": "5 минут",
			},
			args: args{
				from:       "MyApp <no-reply@domain.tld>",
				recipients: []string{"test@domain.tld"},
				subject:    "Auth code",
			},
			want: result{
				from:  []string{`"MyApp" <no-reply@domain.tld>`},
				to:    []string{"<test@domain.tld>"},
				fname: "testdata/auth_code.expected.html",
			},
		},
		{
			name: "assemble message: successful registration template",
			htpl: TemplateRegisterSuccess,
			data: map[string]any{
				"sysAppURL":    "https://domain.tld",
				"userID":       "01J8SCNHRR83ANJVPV3BKKE61H",
				"activateCode": "C4rKm3sT5vWxYz2A4D6F7H9KMNPRSTUVWXYZacde",
				"timeString":   "7 дней",
			},
			args: args{
				from:       "MyApp <no-reply@domain.tld>",
				recipients: []string{"test@domain.tld"},
				subject:    "Successful registration",
			},
			want: result{
				from:  []string{`"MyApp" <no-reply@domain.tld>`},
				to:    []string{"<test@domain.tld>"},
				fname: "testdata/register_success.expected.html",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			htpl, err := getTemplate(tt.htpl)
			require.NoError(t, err)

			content, err := assembleContent(htpl, tt.data)
			require.NoError(t, err)

			got, err := assembleMessage(tt.args.from, tt.args.recipients, tt.args.subject, content)
			require.NoError(t, err)
			assert.Equal(t, tt.want.from, got.GetFromString())
			assert.Equal(t, tt.want.to, got.GetToString())

			actual, err := got.GetParts()[0].GetContent()
			require.NoError(t, err)

			expected := contentFromFile(t, tt.want.fname)
			assert.Equal(t, string(expected), string(actual))
		})
	}
}

func contentFromFile(t *testing.T, fpath string) []byte {
	t.Helper()

	b, err := os.ReadFile(fpath)
	require.NoError(t, err)

	return b
}

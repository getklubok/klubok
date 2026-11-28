package fanout

import (
	"klubok/internal/application/websocket"
	"klubok/internal/domain"
)

// cursorFromMessage восстанавливает позицию курсора из декодированного JSON поля Data.
// После прохождения через JSON структурные поля превращаются в map[string]any.
func cursorFromMessage(msg websocket.Message) (domain.WebSocketCursorPosition, bool) {
	data, ok := msg.Data.(map[string]any)
	if !ok {
		return domain.WebSocketCursorPosition{}, false
	}

	cursor := domain.WebSocketCursorPosition{
		UserID:   domain.UserID(stringField(data, "userId")),
		Username: stringField(data, "username"),
		X:        floatField(data, "x"),
		Y:        floatField(data, "y"),
	}

	if cursor.UserID == "" {
		return domain.WebSocketCursorPosition{}, false
	}

	return cursor, true
}

// userFromMessage восстанавливает пользователя из декодированного JSON поля Data.
func userFromMessage(msg websocket.Message) (domain.WebSocketUser, bool) {
	data, ok := msg.Data.(map[string]any)
	if !ok {
		return domain.WebSocketUser{}, false
	}

	user := domain.WebSocketUser{
		ID:       domain.UserID(stringField(data, "id")),
		Username: stringField(data, "username"),
	}

	if user.ID == "" {
		return domain.WebSocketUser{}, false
	}

	return user, true
}

func stringField(data map[string]any, key string) string {
	if value, ok := data[key].(string); ok {
		return value
	}

	return ""
}

func floatField(data map[string]any, key string) float64 {
	if value, ok := data[key].(float64); ok {
		return value
	}

	return 0
}

package mcp

const (
	toolCreateDiagram      = "create_diagram"
	toolListDiagrams       = "list_diagrams"
	toolGetDiagram         = "get_diagram"
	toolUpdateDiagramTitle = "update_diagram_title"
	toolCreateShape        = "create_shape"
	toolUpdateShape        = "update_shape"
	toolDeleteShape        = "delete_shape"
	toolCreateConnection   = "create_connection"
	toolDeleteConnection   = "delete_connection"
	toolApplyChanges       = "apply_diagram_changes"
	toolImportDiagram      = "import_diagram"
	toolListComments       = "list_comments"
	toolAddComment         = "add_comment"

	defaultShapeFill   = "#ffffff"
	defaultShapeStroke = "#000000"
	defaultScale       = 1.0
)

type shapeOut struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Text      string  `json:"text"`
	Fill      string  `json:"fill"`
	Stroke    string  `json:"stroke"`
	TextAlign string  `json:"textAlign"`
	Order     string  `json:"order"`
	ImageID   string  `json:"imageId,omitempty"`
}

type connectionOut struct {
	FromShapeID string `json:"fromShapeId"`
	ToShapeID   string `json:"toShapeId"`
}

type commentOut struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	UserName  string `json:"userName"`
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
	IsUnread  bool   `json:"isUnread"`
}

type commentStatsOut struct {
	ShapeID      string `json:"shapeId"`
	CommentCount int32  `json:"commentCount"`
	UnreadCount  int32  `json:"unreadCount"`
}

type diagramCreatedOut struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Permission string `json:"permission"`
}

type diagramListItemOut struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	Permission         string `json:"permission"`
	UnreadCommentCount int32  `json:"unreadCommentCount"`
}

type listDiagramsOut struct {
	Diagrams []diagramListItemOut `json:"diagrams"`
}

type diagramOut struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	Permission   string            `json:"permission"`
	Shapes       []shapeOut        `json:"shapes"`
	Connections  []connectionOut   `json:"connections"`
	CommentStats []commentStatsOut `json:"commentStats"`
}

type updateTitleOut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type deleteShapeOut struct {
	ShapeID string `json:"shapeId"`
}

type applyChangesOut struct {
	ShapeIDs map[string]string `json:"shapeIds"` //nolint:tagliatelle // camelCase по контракту MCP
}

type listCommentsOut struct {
	Comments []commentOut `json:"comments"`
}

type createDiagramInput struct {
	Title string `json:"title" jsonschema:"Заголовок новой диаграммы"`
}

type listDiagramsInput struct{}

type diagramIDInput struct {
	DiagramID string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
}

type updateDiagramTitleInput struct {
	DiagramID string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	Title     string `json:"title" jsonschema:"Новый заголовок диаграммы"`
}

type createShapeInput struct {
	DiagramID string   `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	Type      string   `json:"type" jsonschema:"Тип шейпа: square, ellipse, diamond, box или text"`
	X         *float64 `json:"x" jsonschema:"Координата X левого верхнего угла"`
	Y         *float64 `json:"y" jsonschema:"Координата Y левого верхнего угла"`
	Width     *float64 `json:"width,omitempty" jsonschema:"Ширина шейпа"`
	Height    *float64 `json:"height,omitempty" jsonschema:"Высота шейпа"`
	Text      string   `json:"text" jsonschema:"Текст шейпа"`
	Fill      string   `json:"fill,omitempty" jsonschema:"Цвет заливки"`
	Stroke    string   `json:"stroke,omitempty" jsonschema:"Цвет обводки"`
	TextAlign string   `json:"textAlign,omitempty" jsonschema:"Выравнивание текста: left, center или right"`
	Order     string   `json:"order,omitempty" jsonschema:"Ключ порядка отрисовки"`
}

type updateShapeInput struct {
	DiagramID string   `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	ShapeID   string   `json:"shapeId" jsonschema:"Идентификатор изменяемого шейпа"`
	Type      *string  `json:"type,omitempty" jsonschema:"Новый тип шейпа"`
	X         *float64 `json:"x,omitempty" jsonschema:"Новая координата X"`
	Y         *float64 `json:"y,omitempty" jsonschema:"Новая координата Y"`
	Width     *float64 `json:"width,omitempty" jsonschema:"Новая ширина шейпа"`
	Height    *float64 `json:"height,omitempty" jsonschema:"Новая высота шейпа"`
	Text      *string  `json:"text,omitempty" jsonschema:"Новый текст шейпа"`
	Fill      *string  `json:"fill,omitempty" jsonschema:"Новый цвет заливки"`
	Stroke    *string  `json:"stroke,omitempty" jsonschema:"Новый цвет обводки"`
	TextAlign *string  `json:"textAlign,omitempty" jsonschema:"Новое выравнивание текста"`
	Order     *string  `json:"order,omitempty" jsonschema:"Новый ключ порядка отрисовки"`
}

type deleteShapeInput struct {
	DiagramID string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	ShapeID   string `json:"shapeId" jsonschema:"Идентификатор удаляемого шейпа"`
}

type connectionInput struct {
	DiagramID   string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	FromShapeID string `json:"fromShapeId" jsonschema:"Идентификатор исходного шейпа"`
	ToShapeID   string `json:"toShapeId" jsonschema:"Идентификатор целевого шейпа"`
}

type batchConnectionInput struct {
	FromShapeID string `json:"fromShapeId" jsonschema:"Идентификатор, key или id исходного шейпа"`
	ToShapeID   string `json:"toShapeId" jsonschema:"Идентификатор, key или id целевого шейпа"`
}

// batchShapeInput описывает шейп в пакетном изменении. Для нового шейпа
// обязательны type, x, y и text; для существующего (с id) передаются только
// изменяемые поля.
type batchShapeInput struct {
	Key       string   `json:"key,omitempty" jsonschema:"Временный ключ нового шейпа в пакете"`
	ID        string   `json:"id,omitempty" jsonschema:"Идентификатор существующего шейпа"`
	Type      *string  `json:"type,omitempty" jsonschema:"Тип шейпа: square, ellipse, diamond, box или text"`
	X         *float64 `json:"x,omitempty" jsonschema:"Координата X левого верхнего угла"`
	Y         *float64 `json:"y,omitempty" jsonschema:"Координата Y левого верхнего угла"`
	Width     *float64 `json:"width,omitempty" jsonschema:"Ширина шейпа"`
	Height    *float64 `json:"height,omitempty" jsonschema:"Высота шейпа"`
	Text      *string  `json:"text,omitempty" jsonschema:"Текст шейпа"`
	Fill      *string  `json:"fill,omitempty" jsonschema:"Цвет заливки"`
	Stroke    *string  `json:"stroke,omitempty" jsonschema:"Цвет обводки"`
	TextAlign *string  `json:"textAlign,omitempty" jsonschema:"Выравнивание текста: left, center или right"`
	Order     *string  `json:"order,omitempty" jsonschema:"Ключ порядка отрисовки"`
}

type applyChangesInput struct {
	DiagramID         string                 `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	UpsertShapes      []batchShapeInput      `json:"upsertShapes,omitempty" jsonschema:"Создаваемые или изменяемые шейпы"`
	DeleteShapeIDs    []string               `json:"deleteShapeIds,omitempty" jsonschema:"Идентификаторы удаляемых шейпов"` //nolint:tagliatelle // MCP
	UpsertConnections []batchConnectionInput `json:"upsertConnections,omitempty" jsonschema:"Создаваемые или обновляемые связи"`
	DeleteConnections []batchConnectionInput `json:"deleteConnections,omitempty" jsonschema:"Удаляемые связи"`
}

type importDiagramInput struct {
	Content string `json:"content" jsonschema:"Содержимое JSON-файла .klubok"`
}

type listCommentsInput struct {
	DiagramID string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	ShapeID   string `json:"shapeId" jsonschema:"Идентификатор шейпа"`
}

type addCommentInput struct {
	DiagramID string `json:"diagramId" jsonschema:"Идентификатор диаграммы"`
	ShapeID   string `json:"shapeId" jsonschema:"Идентификатор шейпа"`
	Text      string `json:"text" jsonschema:"Текст комментария"`
}

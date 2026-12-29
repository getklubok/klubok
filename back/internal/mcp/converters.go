package mcp

import (
	"fmt"
	"time"

	"klubok/internal/domain"
)

const (
	mcpTextAlignLeft   = "left"
	mcpTextAlignCenter = "center"
	mcpTextAlignRight  = "right"
)

func validateNonEmpty(fieldName, value string) error {
	if value == "" {
		return validationErrorf("поле %s обязательно", fieldName)
	}

	return nil
}

func validateDiagramID(id string) error {
	return validateNonEmpty("diagramId", id)
}

func validateShapeID(id string) error {
	return validateNonEmpty("shapeId", id)
}

func domainShapeTypeFromMCP(value string) (domain.DiagramShapeType, bool) {
	switch value {
	case "square":
		return domain.DiagramShapeTypeSquare, true
	case "ellipse":
		return domain.DiagramShapeTypeEllipse, true
	case "diamond":
		return domain.DiagramShapeTypeDiamond, true
	case "box":
		return domain.DiagramShapeTypeBox, true
	case "text":
		return domain.DiagramShapeTypeText, true
	case "image":
		return domain.DiagramShapeTypeImage, true
	default:
		return "", false
	}
}

func mcpShapeTypeFromDomain(value domain.DiagramShapeType) (string, bool) {
	switch value {
	case domain.DiagramShapeTypeSquare:
		return "square", true
	case domain.DiagramShapeTypeEllipse, "CIRCLE":
		return "ellipse", true
	case domain.DiagramShapeTypeDiamond:
		return "diamond", true
	case domain.DiagramShapeTypeBox:
		return "box", true
	case domain.DiagramShapeTypeText:
		return "text", true
	case domain.DiagramShapeTypeImage:
		return "image", true
	default:
		return "", false
	}
}

func editableShapeTypeFromMCP(value string) (domain.DiagramShapeType, error) {
	shapeType, ok := domainShapeTypeFromMCP(value)
	if !ok {
		return "", validationErrorf("неподдерживаемый тип шейпа: %q", value)
	}
	if shapeType == domain.DiagramShapeTypeImage {
		return "", validationErrorf("Image-шейпы доступны только для чтения")
	}

	return shapeType, nil
}

func domainTextAlignFromMCP(value string) (domain.DiagramShapeTextAlign, bool) {
	switch value {
	case "", mcpTextAlignCenter:
		return domain.DiagramShapeTextAlignCenter, true
	case mcpTextAlignLeft:
		return domain.DiagramShapeTextAlignLeft, true
	case mcpTextAlignRight:
		return domain.DiagramShapeTextAlignRight, true
	default:
		return "", false
	}
}

func mcpTextAlignFromDomain(value domain.DiagramShapeTextAlign) string {
	if value == domain.DiagramShapeTextAlignLeft {
		return mcpTextAlignLeft
	}
	if value == domain.DiagramShapeTextAlignRight {
		return mcpTextAlignRight
	}

	return mcpTextAlignCenter
}

func sanitizedShapeText(sanitizer domain.TextSanitizer, raw string) (string, error) {
	text, ok := domain.SanitizeNonEmpty(sanitizer, raw)
	if !ok {
		return "", validationErrorf("текст шейпа не должен быть пустым")
	}

	return text, nil
}

type newShapeParams struct {
	id        domain.ShapeID
	shapeType domain.DiagramShapeType
	x, y      float64
	width     float64
	height    float64
	text      string
	fill      string
	stroke    string
	textAlign domain.DiagramShapeTextAlign
	order     string
}

func newShape(params newShapeParams) (domain.DiagramShape, error) {
	shape := domain.DiagramShape{
		ID:        params.id,
		Type:      params.shapeType,
		Left:      params.x,
		Top:       params.y,
		Width:     params.width,
		Height:    params.height,
		ScaleX:    defaultScale,
		ScaleY:    defaultScale,
		Fill:      params.fill,
		Stroke:    params.stroke,
		Text:      params.text,
		TextAlign: params.textAlign,
		Order:     params.order,
	}
	if err := shape.Validate(); err != nil {
		return domain.DiagramShape{}, validationErrorf("некорректный шейп: %v", err)
	}

	return shape, nil
}

func shapeFromInput(
	in createShapeInput,
	id domain.ShapeID,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	shapeType, err := editableShapeTypeFromMCP(in.Type)
	if err != nil {
		return domain.DiagramShape{}, err
	}
	if in.X == nil || in.Y == nil {
		return domain.DiagramShape{}, validationErrorf("координаты x и y обязательны")
	}

	text, err := sanitizedShapeText(sanitizer, in.Text)
	if err != nil {
		return domain.DiagramShape{}, err
	}
	textAlign, ok := domainTextAlignFromMCP(in.TextAlign)
	if !ok {
		return domain.DiagramShape{}, validationErrorf("неподдерживаемый textAlign: %q", in.TextAlign)
	}

	width := float64(domain.DefaultShapeSize)
	height := float64(domain.DefaultShapeSize)
	if in.Width != nil {
		width = *in.Width
	}
	if in.Height != nil {
		height = *in.Height
	}

	fill := in.Fill
	if fill == "" {
		fill = defaultShapeFill
	}
	stroke := in.Stroke
	if stroke == "" {
		stroke = defaultShapeStroke
	}

	return newShape(newShapeParams{
		id:        id,
		shapeType: shapeType,
		x:         *in.X,
		y:         *in.Y,
		width:     width,
		height:    height,
		text:      text,
		fill:      fill,
		stroke:    stroke,
		textAlign: textAlign,
		order:     in.Order,
	})
}

type shapePatch struct {
	Type      *string
	X         *float64
	Y         *float64
	Width     *float64
	Height    *float64
	Text      *string
	Fill      *string
	Stroke    *string
	TextAlign *string
	Order     *string
}

func patchShape(
	existing domain.DiagramShape,
	patch shapePatch,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	if existing.Type == "CIRCLE" {
		existing.Type = domain.DiagramShapeTypeEllipse
	}
	if existing.Type == domain.DiagramShapeTypeImage {
		return domain.DiagramShape{}, validationErrorf("Image-шейпы доступны только для чтения")
	}

	shape := existing
	if err := applyShapeGeometry(&shape, patch); err != nil {
		return domain.DiagramShape{}, err
	}
	if err := applyShapeText(&shape, patch, sanitizer); err != nil {
		return domain.DiagramShape{}, err
	}
	if err := applyShapeStyle(&shape, patch); err != nil {
		return domain.DiagramShape{}, err
	}

	if err := shape.Validate(); err != nil {
		return domain.DiagramShape{}, validationErrorf("некорректный шейп: %v", err)
	}

	return shape, nil
}

func applyShapeGeometry(shape *domain.DiagramShape, patch shapePatch) error {
	if patch.Type != nil {
		shapeType, err := editableShapeTypeFromMCP(*patch.Type)
		if err != nil {
			return err
		}
		shape.Type = shapeType
	}
	if patch.X != nil {
		shape.Left = *patch.X
	}
	if patch.Y != nil {
		shape.Top = *patch.Y
	}
	if patch.Width != nil {
		shape.Width = *patch.Width
	}
	if patch.Height != nil {
		shape.Height = *patch.Height
	}

	return nil
}

func applyShapeText(
	shape *domain.DiagramShape,
	patch shapePatch,
	sanitizer domain.TextSanitizer,
) error {
	if patch.Text == nil {
		return nil
	}
	text, err := sanitizedShapeText(sanitizer, *patch.Text)
	if err != nil {
		return err
	}
	shape.Text = text

	return nil
}

func applyShapeStyle(shape *domain.DiagramShape, patch shapePatch) error {
	if patch.Fill != nil {
		shape.Fill = *patch.Fill
	}
	if patch.Stroke != nil {
		shape.Stroke = *patch.Stroke
	}
	if patch.TextAlign != nil {
		textAlign, ok := domainTextAlignFromMCP(*patch.TextAlign)
		if !ok {
			return validationErrorf("неподдерживаемый textAlign: %q", *patch.TextAlign)
		}
		shape.TextAlign = textAlign
	}
	if patch.Order != nil {
		shape.Order = *patch.Order
	}

	return nil
}

func updateShapeFromInput(
	in updateShapeInput,
	existing domain.DiagramShape,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	return patchShape(existing, shapePatch{
		Type:      in.Type,
		X:         in.X,
		Y:         in.Y,
		Width:     in.Width,
		Height:    in.Height,
		Text:      in.Text,
		Fill:      in.Fill,
		Stroke:    in.Stroke,
		TextAlign: in.TextAlign,
		Order:     in.Order,
	}, sanitizer)
}

func batchShapeFromInput(
	in batchShapeInput,
	id domain.ShapeID,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	if in.Type == nil {
		return domain.DiagramShape{}, validationErrorf("поле type обязательно для нового шейпа")
	}
	if in.X == nil || in.Y == nil {
		return domain.DiagramShape{}, validationErrorf("координаты x и y обязательны для нового шейпа")
	}
	if in.Text == nil {
		return domain.DiagramShape{}, validationErrorf("текст шейпа не должен быть пустым")
	}

	shapeType, err := editableShapeTypeFromMCP(*in.Type)
	if err != nil {
		return domain.DiagramShape{}, err
	}
	text, err := sanitizedShapeText(sanitizer, *in.Text)
	if err != nil {
		return domain.DiagramShape{}, err
	}

	textAlign, err := optionalTextAlign(in.TextAlign)
	if err != nil {
		return domain.DiagramShape{}, err
	}

	defaultSize := float64(domain.DefaultShapeSize)
	return newShape(newShapeParams{
		id:        id,
		shapeType: shapeType,
		x:         *in.X,
		y:         *in.Y,
		width:     optionalFloat(in.Width, defaultSize),
		height:    optionalFloat(in.Height, defaultSize),
		text:      text,
		fill:      optionalColor(in.Fill, defaultShapeFill),
		stroke:    optionalColor(in.Stroke, defaultShapeStroke),
		textAlign: textAlign,
		order:     optionalString(in.Order),
	})
}

func optionalTextAlign(value *string) (domain.DiagramShapeTextAlign, error) {
	raw := optionalString(value)
	textAlign, ok := domainTextAlignFromMCP(raw)
	if !ok {
		return "", validationErrorf("неподдерживаемый textAlign: %q", raw)
	}

	return textAlign, nil
}

func optionalFloat(value *float64, fallback float64) float64 {
	if value != nil {
		return *value
	}

	return fallback
}

func optionalColor(value *string, fallback string) string {
	if value != nil && *value != "" {
		return *value
	}

	return fallback
}

func optionalString(value *string) string {
	if value != nil {
		return *value
	}

	return ""
}

func batchUpdateShapeFromInput(
	in batchShapeInput,
	existing domain.DiagramShape,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	return patchShape(existing, shapePatch{
		Type:      in.Type,
		X:         in.X,
		Y:         in.Y,
		Width:     in.Width,
		Height:    in.Height,
		Text:      in.Text,
		Fill:      in.Fill,
		Stroke:    in.Stroke,
		TextAlign: in.TextAlign,
		Order:     in.Order,
	}, sanitizer)
}

func shapeToMCP(src domain.DiagramShape) (shapeOut, error) {
	shapeType, ok := mcpShapeTypeFromDomain(src.Type)
	if !ok {
		return shapeOut{}, fmt.Errorf("unknown shape type: %s", src.Type)
	}
	if src.Width == 0 {
		src.Width = domain.DefaultShapeSize
	}
	if src.Height == 0 {
		src.Height = domain.DefaultShapeSize
	}

	out := shapeOut{
		ID:        src.ID.String(),
		Type:      shapeType,
		X:         src.Left,
		Y:         src.Top,
		Width:     src.Width,
		Height:    src.Height,
		Text:      src.Text,
		Fill:      src.Fill,
		Stroke:    src.Stroke,
		TextAlign: mcpTextAlignFromDomain(src.TextAlign),
		Order:     src.Order,
	}
	if src.Type == domain.DiagramShapeTypeImage {
		out.ImageID = src.Img
	}

	return out, nil
}

func shapesToMCP(src []domain.DiagramShape) ([]shapeOut, error) {
	out := make([]shapeOut, 0, len(src))
	for _, item := range src {
		shape, err := shapeToMCP(item)
		if err != nil {
			return nil, err
		}
		out = append(out, shape)
	}

	return out, nil
}

func connectionsToMCP(src []domain.DiagramConnection) []connectionOut {
	out := make([]connectionOut, 0, len(src))
	for _, item := range src {
		out = append(out, connectionOut{
			FromShapeID: item.FromShapeID.String(),
			ToShapeID:   item.ToShapeID.String(),
		})
	}

	return out
}

func commentStatsToMCP(src []domain.DiagramShapeCommentStat) []commentStatsOut {
	out := make([]commentStatsOut, 0, len(src))
	for _, item := range src {
		out = append(out, commentStatsOut{
			ShapeID:      item.ShapeID.String(),
			CommentCount: item.CommentCount,
			UnreadCount:  item.UnreadCount,
		})
	}

	return out
}

func commentToMCP(src domain.DiagramComment) commentOut {
	return commentOut{
		ID:        src.ID.String(),
		UserID:    src.UserID.String(),
		UserName:  src.UserName,
		Text:      src.Text,
		CreatedAt: src.CreatedAt.Format(time.RFC3339),
		IsUnread:  src.IsUnread,
	}
}

func commentsToMCP(src []domain.DiagramComment) []commentOut {
	out := make([]commentOut, 0, len(src))
	for _, item := range src {
		out = append(out, commentToMCP(item))
	}

	return out
}

func diagramToMCP(src domain.Diagram) diagramCreatedOut {
	return diagramCreatedOut{
		ID:         src.ID.String(),
		Title:      src.Title,
		Permission: src.Permission.String(),
	}
}

func diagramListToMCP(src []domain.Diagram) listDiagramsOut {
	items := make([]diagramListItemOut, 0, len(src))
	for _, item := range src {
		items = append(items, diagramListItemOut{
			ID:                 item.ID.String(),
			Title:              item.Title,
			Permission:         item.Permission.String(),
			UnreadCommentCount: item.UnreadCommentCount,
		})
	}

	return listDiagramsOut{Diagrams: items}
}

func diagramInfoToMCP(info domain.DiagramInfo) (diagramOut, error) {
	shapes, err := shapesToMCP(info.Shapes)
	if err != nil {
		return diagramOut{}, err
	}

	return diagramOut{
		ID:           info.ID.String(),
		Title:        info.Title,
		Permission:   info.Permission.String(),
		Shapes:       shapes,
		Connections:  connectionsToMCP(info.Connections),
		CommentStats: commentStatsToMCP(info.ShapeCommentStats),
	}, nil
}

func findDiagramShape(info domain.DiagramInfo, shapeID domain.ShapeID) (domain.DiagramShape, bool) {
	for _, shape := range info.Shapes {
		if shape.ID == shapeID {
			return shape, true
		}
	}

	return domain.DiagramShape{}, false
}

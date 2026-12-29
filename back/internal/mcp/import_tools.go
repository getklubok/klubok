package mcp

import (
	"context"
	"encoding/json"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"klubok/internal/domain"
)

const (
	klubokFileSource          = "https://github.com/getklubok/klubok"
	klubokFileType            = "klubok"
	klubokConnectionEndpoints = 2
)

type klubokFile struct {
	Source      string        `json:"source"`
	Type        string        `json:"type"`
	Title       string        `json:"title"`
	Shapes      []klubokShape `json:"shapes"`
	Connections [][]int       `json:"connections"`
}

type klubokShape struct {
	ID        int     `json:"id"`
	Type      string  `json:"type"`
	Left      float64 `json:"left"`
	Top       float64 `json:"top"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Fill      string  `json:"fill"`
	Stroke    string  `json:"stroke"`
	Text      string  `json:"text"`
	TextAlign string  `json:"textAlign"`
	Order     string  `json:"order"`
}

func (t *Tools) importDiagram(
	ctx context.Context,
	_ *sdkmcp.CallToolRequest,
	in importDiagramInput,
) (*sdkmcp.CallToolResult, diagramCreatedOut, error) {
	userID, err := claimsUserID(ctx)
	if err != nil {
		return t.errorResult(ctx, toolImportDiagram, "", "", err), diagramCreatedOut{}, nil
	}

	info, err := parseKlubok(in.Content, t.sanitizer)
	if err != nil {
		return t.errorResult(ctx, toolImportDiagram, userID.String(), "", err), diagramCreatedOut{}, nil
	}
	info.Permission = domain.DiagramCollaboratorPermissionOwner

	d, err := t.diagrams.Import(ctx, userID, info)
	if err != nil {
		return t.errorResult(ctx, toolImportDiagram, userID.String(), "", err), diagramCreatedOut{}, nil
	}

	return nil, diagramToMCP(d), nil
}

func parseKlubok(content string, sanitizer domain.TextSanitizer) (domain.DiagramInfo, error) {
	var file klubokFile
	if err := json.Unmarshal([]byte(content), &file); err != nil {
		return domain.DiagramInfo{}, validationErrorf("некорректный JSON .klubok")
	}
	if file.Source != klubokFileSource || file.Type != klubokFileType {
		return domain.DiagramInfo{}, validationErrorf("неизвестный формат файла .klubok")
	}

	title, ok := domain.SanitizeNonEmpty(sanitizer, file.Title)
	if !ok {
		return domain.DiagramInfo{}, validationErrorf("заголовок не должен быть пустым")
	}
	shapes, shapeIDs, err := parseKlubokShapes(file.Shapes, sanitizer)
	if err != nil {
		return domain.DiagramInfo{}, err
	}
	connections, err := parseKlubokConnections(file.Connections, shapeIDs)
	if err != nil {
		return domain.DiagramInfo{}, err
	}

	return domain.DiagramInfo{
		Title:       title,
		Shapes:      shapes,
		Connections: connections,
	}, nil
}

func parseKlubokShapes(
	items []klubokShape,
	sanitizer domain.TextSanitizer,
) ([]domain.DiagramShape, map[int]domain.ShapeID, error) {
	shapes := make([]domain.DiagramShape, 0, len(items))
	shapeIDs := make(map[int]domain.ShapeID, len(items))
	seenKlubokIDs := make(map[int]struct{}, len(items))
	for i, item := range items {
		shapeType, supported := domainShapeTypeFromMCP(item.Type)
		if !supported {
			return nil, nil, validationErrorf(
				"шейп %d: неподдерживаемый тип %q", i, item.Type,
			)
		}
		if _, duplicate := seenKlubokIDs[item.ID]; duplicate {
			return nil, nil, validationErrorf(
				"шейп %d: повторяющийся идентификатор %d", i, item.ID,
			)
		}
		seenKlubokIDs[item.ID] = struct{}{}
		// Image-шейпы при JSON-импорте не переносятся: у них нет в файле
		// ссылки на изображение, а связи с ними отбрасываются.
		if shapeType == domain.DiagramShapeTypeImage {
			continue
		}

		shape, err := parseKlubokShape(i, item, shapeType, sanitizer)
		if err != nil {
			return nil, nil, err
		}
		shapeIDs[item.ID] = shape.ID
		shapes = append(shapes, shape)
	}

	return shapes, shapeIDs, nil
}

func parseKlubokShape(
	index int,
	item klubokShape,
	shapeType domain.DiagramShapeType,
	sanitizer domain.TextSanitizer,
) (domain.DiagramShape, error) {
	text, ok := domain.SanitizeNonEmpty(sanitizer, item.Text)
	if !ok {
		return domain.DiagramShape{}, validationErrorf(
			"шейп %d: текст не должен быть пустым", index,
		)
	}
	textAlign, ok := domainTextAlignFromMCP(item.TextAlign)
	if !ok {
		return domain.DiagramShape{}, validationErrorf(
			"шейп %d: неподдерживаемый textAlign %q", index, item.TextAlign,
		)
	}

	shape := domain.DiagramShape{
		ID:        domain.ShapeID(domain.NewID()),
		Type:      shapeType,
		Left:      item.Left,
		Top:       item.Top,
		Width:     item.Width,
		Height:    item.Height,
		ScaleX:    defaultScale,
		ScaleY:    defaultScale,
		Fill:      item.Fill,
		Stroke:    item.Stroke,
		Text:      text,
		TextAlign: textAlign,
		Order:     item.Order,
	}
	if err := shape.Validate(); err != nil {
		return domain.DiagramShape{}, validationErrorf("шейп %d: %v", index, err)
	}

	return shape, nil
}

func parseKlubokConnections(
	pairs [][]int,
	shapeIDs map[int]domain.ShapeID,
) ([]domain.DiagramConnection, error) {
	connections := make([]domain.DiagramConnection, 0, len(pairs))
	for i, pair := range pairs {
		if len(pair) != klubokConnectionEndpoints {
			return nil, validationErrorf(
				"связь %d: ожидается массив из двух идентификаторов", i,
			)
		}
		fromID, fromOK := shapeIDs[pair[0]]
		toID, toOK := shapeIDs[pair[1]]
		if !fromOK || !toOK {
			continue
		}
		connections = append(connections, domain.DiagramConnection{
			FromShapeID: fromID,
			ToShapeID:   toID,
		})
	}

	return connections, nil
}

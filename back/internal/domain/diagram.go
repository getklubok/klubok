package domain

import (
	"errors"
	"fmt"
	"time"
)

const (
	DefaultShapeSize = 100
)

var (
	ErrDiagramNotFound  = errors.New("diagram not found")
	ErrDiagramForbidden = errors.New("diagram forbidden")
	ErrInvalidShape     = errors.New("invalid shape")
)

type DiagramInfo struct {
	ID                DiagramID
	Title             string
	Permission        DiagramCollaboratorPermission
	MaxImages         int
	Shapes            []DiagramShape
	Connections       []DiagramConnection
	ShapeCommentStats []DiagramShapeCommentStat
}

type Diagram struct {
	ID               DiagramID
	Title            string
	Permission       DiagramCollaboratorPermission
	HasCollaborators bool
	HasEmbeds        bool
	CreatedAt        time.Time
	UpdatedAt        time.Time

	UnreadCommentCount int32
}

type DiagramShape struct {
	ID        ShapeID               `json:"id"`
	Type      DiagramShapeType      `json:"tp"`            //nolint:tagliatelle // Optimization
	Left      float64               `json:"l"`             //nolint:tagliatelle // Optimization
	Top       float64               `json:"t"`             //nolint:tagliatelle // Optimization
	Width     float64               `json:"w"`             //nolint:tagliatelle // Optimization
	Height    float64               `json:"h"`             //nolint:tagliatelle // Optimization
	ScaleX    float64               `json:"sx"`            //nolint:tagliatelle // Optimization
	ScaleY    float64               `json:"sy"`            //nolint:tagliatelle // Optimization
	Fill      string                `json:"fc"`            //nolint:tagliatelle // Optimization
	Stroke    string                `json:"sc"`            //nolint:tagliatelle // Optimization
	Text      string                `json:"txt"`           //nolint:tagliatelle // Optimization
	TextAlign DiagramShapeTextAlign `json:"ta,omitempty"`  //nolint:tagliatelle // Optimization
	Order     string                `json:"o"`             //nolint:tagliatelle // Optimization
	Img       string                `json:"img,omitempty"` //nolint:tagliatelle // Optimization
	Pv        string                `json:"pv,omitempty"`
}

// Validate проверяет тип шейпа и связку с изображением: ссылка на изображение
// обязана быть только у Image-шейпа и обязана быть корректным ULID.
func (s DiagramShape) Validate() error {
	switch s.Type {
	case DiagramShapeTypeSquare,
		DiagramShapeTypeEllipse,
		DiagramShapeTypeDiamond,
		DiagramShapeTypeBox,
		DiagramShapeTypeText:
		if s.Img != "" {
			return fmt.Errorf("%w: img is allowed only for image shape", ErrInvalidShape)
		}

		return nil
	case DiagramShapeTypeImage:
		if !IsID(s.Img) {
			return fmt.Errorf("%w: image shape has invalid img %q", ErrInvalidShape, s.Img)
		}

		return nil
	default:
		return fmt.Errorf("%w: unknown shape type: %s", ErrInvalidShape, s.Type)
	}
}

type DiagramShapeTextAlign string

func (v DiagramShapeTextAlign) String() string {
	return string(v)
}

const (
	DiagramShapeTextAlignLeft   DiagramShapeTextAlign = "left"
	DiagramShapeTextAlignCenter DiagramShapeTextAlign = "center"
	DiagramShapeTextAlignRight  DiagramShapeTextAlign = "right"
)

type DiagramShapeType string

func (v DiagramShapeType) String() string {
	return string(v)
}

const (
	DiagramShapeTypeSquare  DiagramShapeType = "SQUARE"
	DiagramShapeTypeEllipse DiagramShapeType = "ELLIPSE"
	DiagramShapeTypeDiamond DiagramShapeType = "DIAMOND"
	DiagramShapeTypeBox     DiagramShapeType = "BOX"
	DiagramShapeTypeText    DiagramShapeType = "TEXT"
	DiagramShapeTypeImage   DiagramShapeType = "IMAGE"
)

// DiagramShapeWire — шейп в wire-формате DiagramShape из openapi: tp — компактный
// код (S/E/D/B/T/I), а не доменное имя. REST-ответы проходят через oas-конвертер
// и отдают именно такой формат, поэтому клиенты ожидают его и в WS-рассылке.
// Сырой DiagramShape в WS шлёт tp "BOX" и ломает маппер клиента — используйте
// Wire для любого шейпа, уходящего в WebSocket-сообщении.
type DiagramShapeWire struct {
	ID        ShapeID               `json:"id"`
	Type      string                `json:"tp"`           //nolint:tagliatelle // Optimization
	Left      float64               `json:"l"`            //nolint:tagliatelle // Optimization
	Top       float64               `json:"t"`            //nolint:tagliatelle // Optimization
	Width     float64               `json:"w"`            //nolint:tagliatelle // Optimization
	Height    float64               `json:"h"`            //nolint:tagliatelle // Optimization
	ScaleX    float64               `json:"sx"`           //nolint:tagliatelle // Optimization
	ScaleY    float64               `json:"sy"`           //nolint:tagliatelle // Optimization
	Fill      string                `json:"fc"`           //nolint:tagliatelle // Optimization
	Stroke    string                `json:"sc"`           //nolint:tagliatelle // Optimization
	Text      string                `json:"txt"`          //nolint:tagliatelle // Optimization
	TextAlign DiagramShapeTextAlign `json:"ta,omitempty"` //nolint:tagliatelle // Optimization
	Order     string                `json:"o"`            //nolint:tagliatelle // Optimization
	Img       string                `json:"img,omitempty"`
	Pv        string                `json:"pv,omitempty"`
}

// Wire конвертирует шейп в wire-формат для WebSocket-рассылки.
func (s DiagramShape) Wire() (DiagramShapeWire, error) {
	var code string
	switch s.Type {
	case DiagramShapeTypeSquare:
		code = "S"
	case DiagramShapeTypeEllipse, "CIRCLE":
		code = "E"
	case DiagramShapeTypeDiamond:
		code = "D"
	case DiagramShapeTypeBox:
		code = "B"
	case DiagramShapeTypeText:
		code = "T"
	case DiagramShapeTypeImage:
		code = "I"
	default:
		return DiagramShapeWire{}, fmt.Errorf("unknown shape type: %s", s.Type)
	}

	return DiagramShapeWire{
		ID:        s.ID,
		Type:      code,
		Left:      s.Left,
		Top:       s.Top,
		Width:     s.Width,
		Height:    s.Height,
		ScaleX:    s.ScaleX,
		ScaleY:    s.ScaleY,
		Fill:      s.Fill,
		Stroke:    s.Stroke,
		Text:      s.Text,
		TextAlign: s.TextAlign,
		Order:     s.Order,
		Img:       s.Img,
		Pv:        s.Pv,
	}, nil
}

type DiagramConnection struct {
	FromShapeID ShapeID `json:"fid"` //nolint:tagliatelle // Optimization
	ToShapeID   ShapeID `json:"tid"` //nolint:tagliatelle // Optimization
}

type DiagramShapeCommentStat struct {
	ShapeID      ShapeID
	CommentCount int32
	UnreadCount  int32
}

type DiagramComment struct {
	ID             CommentID `json:"id"`
	DiagramID      DiagramID `json:"diagramId"`
	DiagramShapeID ShapeID   `json:"diagramShapeId"`
	UserID         UserID    `json:"userId"`
	UserName       string    `json:"userName"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"createdAt"`
	IsUnread       bool      `json:"isUnread"`
}

type DiagramCollaborator struct {
	ID         CollaboratorID
	DiagramID  DiagramID
	UserID     UserID
	UserName   string
	Permission DiagramCollaboratorPermission
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type DiagramCollaboratorPermission string

func (v DiagramCollaboratorPermission) String() string {
	return string(v)
}

const (
	DiagramCollaboratorPermissionOwner DiagramCollaboratorPermission = "OWNER"
	DiagramCollaboratorPermissionView  DiagramCollaboratorPermission = "VIEW"
	DiagramCollaboratorPermissionEdit  DiagramCollaboratorPermission = "EDIT"
)

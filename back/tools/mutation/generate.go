package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
)

const (
	boolTrue  = "true"
	boolFalse = "false"
)

// Mutant описывает одну замену в исходном файле и результат её проверки тестами.
type Mutant struct {
	ID       string `json:"id"`
	File     string `json:"file"`
	Package  string `json:"package"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Operator string `json:"operator"`
	From     string `json:"from"`
	To       string `json:"to"`
	Status   string `json:"status,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type mutationEdit struct {
	pos      token.Pos
	from     string
	to       string
	operator string
}

func generateMutants(relPath string, src []byte) ([]Mutant, error) {
	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, relPath, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", relPath, err)
	}
	if ast.IsGenerated(file) {
		return nil, nil
	}

	mutants, err := buildMutants(fset, relPath, src, collectEdits(file))
	if err != nil {
		return nil, err
	}
	slices.SortFunc(mutants, func(a, b Mutant) int {
		return a.Start - b.Start
	})

	return mutants, nil
}

func collectEdits(file *ast.File) []mutationEdit {
	var edits []mutationEdit

	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BinaryExpr:
			addBinaryEdit(&edits, n)
		case *ast.AssignStmt:
			addAssignEdit(&edits, n)
		case *ast.IncDecStmt:
			addIncDecEdit(&edits, n)
		case *ast.UnaryExpr:
			addUnaryEdit(&edits, n)
		case *ast.Ident:
			addBoolEdit(&edits, n)
		default:
		}
		return true
	})

	return edits
}

func addBinaryEdit(edits *[]mutationEdit, node *ast.BinaryExpr) {
	if from, to, ok := mutateBinaryOp(node.Op); ok {
		*edits = append(*edits, mutationEdit{pos: node.OpPos, from: from, to: to, operator: "binary_op"})
	}
}

func addAssignEdit(edits *[]mutationEdit, node *ast.AssignStmt) {
	if from, to, ok := mutateAssignOp(node.Tok); ok {
		*edits = append(*edits, mutationEdit{pos: node.TokPos, from: from, to: to, operator: "assign_op"})
	}
}

func addIncDecEdit(edits *[]mutationEdit, node *ast.IncDecStmt) {
	if from, to, ok := mutateIncDec(node.Tok); ok {
		*edits = append(*edits, mutationEdit{pos: node.TokPos, from: from, to: to, operator: "inc_dec"})
	}
}

func addUnaryEdit(edits *[]mutationEdit, node *ast.UnaryExpr) {
	if from, ok := mutateUnaryOp(node.Op); ok {
		*edits = append(*edits, mutationEdit{pos: node.OpPos, from: from, to: "", operator: "unary_op"})
	}
}

func addBoolEdit(edits *[]mutationEdit, node *ast.Ident) {
	if from, to, ok := mutateBoolLiteral(node.Name); ok {
		*edits = append(*edits, mutationEdit{pos: node.Pos(), from: from, to: to, operator: "bool_literal"})
	}
}

func buildMutants(fset *token.FileSet, relPath string, src []byte, edits []mutationEdit) ([]Mutant, error) {
	mutants := make([]Mutant, 0, len(edits))
	seen := make(map[string]struct{}, len(edits))

	for _, edit := range edits {
		position := fset.Position(edit.pos)
		start := position.Offset
		end := start + len(edit.from)
		if start < 0 || end > len(src) || string(src[start:end]) != edit.from {
			return nil, fmt.Errorf("unexpected token %q at %s:%d", edit.from, relPath, position.Line)
		}
		key := fmt.Sprintf("%d:%d:%s", start, end, edit.to)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%s|%s", relPath, start, end, edit.from, edit.to))
		mutants = append(mutants, Mutant{
			ID:       hex.EncodeToString(sum[:8]),
			File:     relPath,
			Line:     position.Line,
			Column:   position.Column,
			Start:    start,
			End:      end,
			Operator: edit.operator,
			From:     edit.from,
			To:       edit.to,
		})
	}

	return mutants, nil
}

func mutateBinaryOp(op token.Token) (from, to string, ok bool) {
	switch op {
	case token.LAND:
		return "&&", "||", true
	case token.LOR:
		return "||", "&&", true
	case token.EQL:
		return "==", "!=", true
	case token.NEQ:
		return "!=", "==", true
	case token.LSS:
		return "<", "<=", true
	case token.LEQ:
		return "<=", "<", true
	case token.GTR:
		return ">", ">=", true
	case token.GEQ:
		return ">=", ">", true
	case token.ADD:
		return "+", "-", true
	case token.SUB:
		return "-", "+", true
	case token.MUL:
		return "*", "/", true
	case token.QUO:
		return "/", "*", true
	default:
		return "", "", false
	}
}

func mutateAssignOp(tok token.Token) (from, to string, ok bool) {
	switch tok {
	case token.ADD_ASSIGN:
		return "+=", "-=", true
	case token.SUB_ASSIGN:
		return "-=", "+=", true
	case token.MUL_ASSIGN:
		return "*=", "/=", true
	case token.QUO_ASSIGN:
		return "/=", "*=", true
	default:
		return "", "", false
	}
}

func mutateIncDec(tok token.Token) (from, to string, ok bool) {
	switch tok {
	case token.INC:
		return "++", "--", true
	case token.DEC:
		return "--", "++", true
	default:
		return "", "", false
	}
}

func mutateUnaryOp(tok token.Token) (from string, ok bool) {
	switch tok {
	case token.NOT:
		return "!", true
	case token.SUB:
		return "-", true
	default:
		return "", false
	}
}

func mutateBoolLiteral(name string) (from, to string, ok bool) {
	switch name {
	case boolTrue:
		return boolTrue, boolFalse, true
	case boolFalse:
		return boolFalse, boolTrue, true
	default:
		return "", "", false
	}
}

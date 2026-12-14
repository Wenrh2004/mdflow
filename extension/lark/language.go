package lark

import "strings"

// codeLanguage maps a Markdown info string onto the published CodeLanguage
// enumeration. mermaid, plantuml, puml, and svg fences are boards and are
// classified by [boardSyntax] before this map is used.
//
// Names are the published labels, compared case-insensitively, plus usual
// Markdown aliases for those same labels (js for JavaScript, py for Python,
// and so on). An unrecognised info string returns 0 so the language field
// is omitted rather than reported as PlainText.
func codeLanguage(info string) int {
	token := infoToken(info)
	if token == "" {
		return 0
	}
	if n, ok := codeLanguages[token]; ok {
		return n
	}
	return 0
}

func infoToken(info string) string {
	info = strings.TrimSpace(info)
	if i := strings.IndexAny(info, " \t"); i >= 0 {
		info = info[:i]
	}
	return strings.ToLower(info)
}

// boardSyntax reports the parse-API syntax_type for a diagram fence.
// The info word is compared case-insensitively. puml is the usual alias of
// PlantUML. Other fences, including ordinary code, are not boards.
func boardSyntax(info string) (int, bool) {
	switch infoToken(info) {
	case "mermaid":
		return SyntaxMermaid, true
	case "plantuml", "puml":
		return SyntaxPlantUML, true
	case "svg":
		return SyntaxSVG, true
	default:
		return 0, false
	}
}

// Published CodeLanguage values. Aliases are listed next to the label they
// name. https://open.feishu.cn/document/docs/docs/data-structure/block
var codeLanguages = map[string]int{
	"plaintext": 1, "text": 1, "txt": 1,
	"abap":     2,
	"ada":      3,
	"apache":   4,
	"apex":     5,
	"assembly": 6,
	"bash":     7,
	"csharp":   8, "c#": 8, "cs": 8,
	"c++": 9, "cpp": 9,
	"c":            10,
	"cobol":        11,
	"css":          12,
	"coffeescript": 13, "coffee": 13,
	"d":          14,
	"dart":       15,
	"delphi":     16,
	"django":     17,
	"dockerfile": 18,
	"erlang":     19,
	"fortran":    20,
	"foxpro":     21,
	"go":         22, "golang": 22,
	"groovy":   23,
	"html":     24,
	"htmlbars": 25,
	"http":     26,
	"haskell":  27, "hs": 27,
	"json":       28,
	"java":       29,
	"javascript": 30, "js": 30,
	"julia":  31,
	"kotlin": 32, "kt": 32,
	"latex": 33, "tex": 33,
	"lisp":     34,
	"logo":     35,
	"lua":      36,
	"matlab":   37,
	"makefile": 38, "make": 38,
	"markdown": 39, "md": 39,
	"nginx":     40,
	"objective": 41, "objective-c": 41, "objectivec": 41, "objc": 41,
	"openedgeabl": 42,
	"php":         43,
	"perl":        44,
	"postscript":  45,
	"powershell":  46, "ps1": 46,
	"prolog":   47,
	"protobuf": 48, "proto": 48,
	"python": 49, "py": 49,
	"r":    50,
	"rpg":  51,
	"ruby": 52, "rb": 52,
	"rust": 53, "rs": 53,
	"sas":     54,
	"scss":    55,
	"sql":     56,
	"scala":   57,
	"scheme":  58,
	"scratch": 59,
	"shell":   60, "sh": 60,
	"swift":      61,
	"thrift":     62,
	"typescript": 63, "ts": 63,
	"vbscript": 64,
	"visual":   65, "visualbasic": 65, "visual-basic": 65, "vb": 65,
	"xml":  66,
	"yaml": 67, "yml": 67,
	"cmake":   68,
	"diff":    69,
	"gherkin": 70,
	"graphql": 71, "gql": 71,
	"glsl":       72,
	"properties": 73,
	"solidity":   74, "sol": 74,
	"toml": 75,
}

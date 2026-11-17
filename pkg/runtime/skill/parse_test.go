package skill

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const pdfFormsSkillFile = `---
name: pdf-forms
description: Fill in PDF forms. Use when the user gives you a form to complete.
license: MIT
---

# Filling forms

Read reference/fields.md first.
`

func TestParseArchiveWithSkillFileAtRoot(t *testing.T) {
	s, err := ParseArchive(zipOf(t, map[string]string{
		"SKILL.md":            pdfFormsSkillFile,
		"reference/fields.md": "Every field has a name.",
		"forms.md":            "Forms.",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "pdf-forms" {
		t.Errorf("name = %q", s.Name)
	}
	if s.Description != "Fill in PDF forms. Use when the user gives you a form to complete." {
		t.Errorf("description = %q", s.Description)
	}
	if s.Instructions != "# Filling forms\n\nRead reference/fields.md first." {
		t.Errorf("instructions = %q", s.Instructions)
	}
	if len(s.Files) != 3 || s.Files[0].Path != "SKILL.md" || s.Files[0].Content != pdfFormsSkillFile ||
		s.Files[1].Path != "forms.md" || s.Files[2].Path != "reference/fields.md" {
		t.Errorf("files = %+v", s.Files)
	}
}

func TestParseArchiveWithSkillFolder(t *testing.T) {
	s, err := ParseArchive(zipOf(t, map[string]string{
		"pdf-forms/SKILL.md":            pdfFormsSkillFile,
		"pdf-forms/reference/fields.md": "Every field has a name.",
		"__MACOSX/pdf-forms/._SKILL.md": "\x00\x01",
		"pdf-forms/.DS_Store":           "\x00\x01",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "pdf-forms" {
		t.Errorf("name = %q", s.Name)
	}
	if len(s.Files) != 2 || s.Files[0].Path != "SKILL.md" || s.Files[1].Path != "reference/fields.md" {
		t.Errorf("files = %+v", s.Files)
	}
}

func TestParseArchiveWithWindowsLineEndings(t *testing.T) {
	s, err := ParseArchive(zipOf(t, map[string]string{
		"SKILL.md": strings.ReplaceAll(pdfFormsSkillFile, "\n", "\r\n"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "pdf-forms" || s.Instructions != "# Filling forms\n\nRead reference/fields.md first." {
		t.Errorf("skill = %+v", s)
	}
}

func TestParseArchiveRefuses(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{
			name:    "no skill file",
			files:   map[string]string{"README.md": "hi"},
			wantErr: "no SKILL.md",
		},
		{
			name: "two skill folders",
			files: map[string]string{
				"a/SKILL.md": pdfFormsSkillFile,
				"b/SKILL.md": pdfFormsSkillFile,
			},
			wantErr: "more than one SKILL.md",
		},
		{
			name: "file outside the skill folder",
			files: map[string]string{
				"pdf-forms/SKILL.md": pdfFormsSkillFile,
				"notes.md":           "stray",
			},
			wantErr: "outside the skill folder",
		},
		{
			name: "scripts folder",
			files: map[string]string{
				"SKILL.md":          pdfFormsSkillFile,
				"scripts/fill.py":   "print('hi')",
				"reference/note.md": "note",
			},
			wantErr: "scripts are not supported",
		},
		{
			name: "binary file",
			files: map[string]string{
				"SKILL.md":        pdfFormsSkillFile,
				"assets/logo.png": "\x89PNG\x00\x00",
			},
			wantErr: "assets/logo.png is not a text file",
		},
		{
			name:    "no front matter",
			files:   map[string]string{"SKILL.md": "# Just instructions"},
			wantErr: "does not start with front matter",
		},
		{
			name:    "unclosed front matter",
			files:   map[string]string{"SKILL.md": "---\nname: a\ndescription: b\n"},
			wantErr: "no --- line",
		},
		{
			name:    "no name",
			files:   map[string]string{"SKILL.md": "---\ndescription: b\n---\nbody"},
			wantErr: "has no name",
		},
		{
			name:    "bad name",
			files:   map[string]string{"SKILL.md": "---\nname: PDF_Forms\ndescription: b\n---\nbody"},
			wantErr: "may only use lowercase letters",
		},
		{
			name:    "no description",
			files:   map[string]string{"SKILL.md": "---\nname: a\n---\nbody"},
			wantErr: "has no description",
		},
		{
			name:    "no instructions",
			files:   map[string]string{"SKILL.md": "---\nname: a\ndescription: b\n---\n\n"},
			wantErr: "has no instructions",
		},
		{
			name:    "unsafe path",
			files:   map[string]string{"SKILL.md": pdfFormsSkillFile, "../evil.md": "x"},
			wantErr: "unsafe path",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseArchive(zipOf(t, tt.files))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseArchiveRefusesTooLargeSkill(t *testing.T) {
	_, err := ParseArchive(zipOf(t, map[string]string{
		"SKILL.md": pdfFormsSkillFile,
		"big.md":   strings.Repeat("a", MaxContentSize),
	}))
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("err = %v", err)
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"a", "pdf-forms", "v2-api", strings.Repeat("a", 64)} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "-a", "a-", "a--b", "A", "a_b", "a b", strings.Repeat("a", 65)} {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want an error", name)
		}
	}
}

func TestParseFilesReadsTheSameLayoutAsAZip(t *testing.T) {
	d, err := ParseFiles([]SourceFile{
		{Path: "pdf-forms/SKILL.md", Content: []byte(pdfFormsSkillFile)},
		{Path: "pdf-forms/./reference/fields.md", Content: []byte("Every field has a name.")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "pdf-forms" || len(d.Files) != 2 || d.Files[1].Path != "reference/fields.md" {
		t.Errorf("definition = %+v", d)
	}
}

func TestParseFilesRefusesTwoFilesAtOnePath(t *testing.T) {
	_, err := ParseFiles([]SourceFile{
		{Path: "SKILL.md", Content: []byte(pdfFormsSkillFile)},
		{Path: "notes.md", Content: []byte("a")},
		{Path: "./notes.md", Content: []byte("b")},
	})
	if err == nil || !strings.Contains(err.Error(), "two files at notes.md") {
		t.Errorf("err = %v", err)
	}
}

func TestParseFilesRefusesAnEmptyPath(t *testing.T) {
	_, err := ParseFiles([]SourceFile{
		{Path: "SKILL.md", Content: []byte(pdfFormsSkillFile)},
		{Path: "", Content: []byte("a")},
	})
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Errorf("err = %v", err)
	}
}

func TestParseFilesKeepsSkillFileAsWritten(t *testing.T) {
	written := "---\r\nname: pdf-forms\r\ndescription: Fill in PDF forms.\r\nlicense: MIT\r\n---\r\n\r\n# Filling forms\r\n"
	d, err := ParseFiles([]SourceFile{{Path: "SKILL.md", Content: []byte(written)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Files) != 1 || d.Files[0].Path != "SKILL.md" || d.Files[0].Content != written {
		t.Errorf("files = %+v, want SKILL.md as written", d.Files)
	}
	if d.Instructions != "# Filling forms" {
		t.Errorf("instructions = %q", d.Instructions)
	}
}

// An edit is checked by the rules of an upload, counting the size of the files
// it keeps; SKILL.md is read only when the edit puts it.
func TestAnEditIsCheckedAgainstTheFilesItKeeps(t *testing.T) {
	skillFile := []byte("---\nname: haiku\ndescription: Write haiku.\n---\nFive, seven, five.\n")
	d, err := ParseEdit(map[string][]byte{"SKILL.md": skillFile, "pond.md": []byte("An old silent pond")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "haiku" || len(d.Files) != 2 || d.Files[0].Path != "SKILL.md" {
		t.Errorf("definition = %+v", d)
	}
	d, err = ParseEdit(map[string][]byte{"pond.md": []byte("An old silent pond")}, 0)
	if err != nil || d.Name != "" {
		t.Errorf("an edit without SKILL.md: name %q, %v", d.Name, err)
	}

	for _, tc := range []struct {
		name     string
		put      map[string][]byte
		keptSize int64
	}{
		{"too large with the kept files", map[string][]byte{"pond.md": []byte("ab")}, MaxContentSize - 1},
		{"not text", map[string][]byte{"pond.md": {0xff, 0}}, 0},
		{"a script", map[string][]byte{"scripts/run.md": []byte("x")}, 0},
		{"a bad SKILL.md", map[string][]byte{"SKILL.md": []byte("no front matter")}, 0},
	} {
		if _, err := ParseEdit(tc.put, tc.keptSize); err == nil {
			t.Errorf("%s: the edit was taken", tc.name)
		}
	}
	if _, err := ParseEdit(map[string][]byte{"pond.md": []byte("ab")}, MaxContentSize-2); err != nil {
		t.Errorf("an edit that just fits: %v", err)
	}
}

// One file may hold at most MaxFileSize bytes, in an upload or an edit.
func TestAFileMayHoldAtMostMaxFileSize(t *testing.T) {
	skillFile := []byte("---\nname: haiku\ndescription: Write haiku.\n---\nFive, seven, five.\n")
	for size, fits := range map[int]bool{MaxFileSize: true, MaxFileSize + 1: false} {
		big := bytes.Repeat([]byte("a"), size)
		_, err := ParseFiles([]SourceFile{{Path: "SKILL.md", Content: skillFile}, {Path: "big.md", Content: big}})
		if (err == nil) != fits {
			t.Errorf("an upload with a file of %d bytes: %v", size, err)
		}
		_, err = ParseEdit(map[string][]byte{"big.md": big}, 0)
		if (err == nil) != fits {
			t.Errorf("an edit with a file of %d bytes: %v", size, err)
		}
	}
}

// The start of a file is cut back to the start of a character the limit falls
// inside, and a file within the limit is read whole.
func TestTheStartOfAFileEndsOnACharacter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    int
	}{
		{"short", "An old silent pond", 18},
		{"exactly the limit", strings.Repeat("a", MaxFileSize), MaxFileSize},
		{"a character across the limit", strings.Repeat("a", MaxFileSize-1) + "é", MaxFileSize - 1},
		{"a character ending at the limit", strings.Repeat("a", MaxFileSize-2) + "é" + "b", MaxFileSize},
		{"a long character across the limit", strings.Repeat("a", MaxFileSize-2) + "😀", MaxFileSize - 2},
	} {
		got, err := ReadFileStart(strings.NewReader(tc.content))
		if err != nil || len(got) != tc.want || !utf8.ValidString(got) {
			t.Errorf("%s: %d bytes, valid %v, %v; want %d", tc.name, len(got), utf8.ValidString(got), err, tc.want)
		}
	}
}

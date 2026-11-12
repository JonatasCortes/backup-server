package model

import (
	"errors"
	"time"
    "strings"
    "testing"
)

func TestValidFolderName(t *testing.T) {
    tests := []struct {
        name string
        input string
        want bool
    }{
        {"nome válido", "Projetos_Faculdade", true},
        {"espaço no meio", "Minhas Fotos", true},
        {"64 letras a", strings.Repeat("a", 64), true},
        {"64 letras é", strings.Repeat("é", 64), true},
        {"texto vazio", "", false},
        {"65 letras a", strings.Repeat("a", 65), false},
        {"espaço no começo", " Fotos", false},
        {"espaço no fim", "Fotos ", false},
        {"só espaços", "   ", false},
        {"quebra de linha", "Fo\ntos", false},
        {"tabulação", "Fo\ttos", false},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
        	got := ValidFolderName(tt.input)

            if got != tt.want {
                t.Errorf(
                    "ValidFolderName(%q) = %v; want %v",
                    tt.input,
                    got,
                    tt.want,
                )
            }
        })
    }
}


func TestValidLabel(t *testing.T) {
    tests := []struct {
        name  string
        input string
        want  bool
    }{
        {"texto vazio", "", true},
        {"texto comum", "Entrega parcial", true},
        {"texto com espaços", "com espaços", true},
        {"100 letras a", strings.Repeat("a", 100), true},
        {"100 letras é", strings.Repeat("é", 100), true},
        {"101 letras a", strings.Repeat("a", 101), false},
        {"quebra de linha", "a\nb", false},
        {"caractere nulo", "a\x00b", false},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := ValidLabel(tt.input)

            if got != tt.want {
                t.Errorf(
                    "ValidLabel(%q) = %v; want %v",
                    tt.input,
                    got,
                    tt.want,
                )
            }
        })
    }
}


func TestValidFilePath(t *testing.T) {
    tests := []struct {
        name  string
        input string
        want  bool
    }{
        {"nome simples", "notas.txt", true},
        {"caminho com dois trechos", "docs/trabalho.txt", true},
        {"caminho com três trechos", "a/b/c.txt", true},
        {"caminho com acentos", "ação/é.txt", true},
        {"arquivo oculto", ".gitignore", true},
        {"pontos consecutivos", "...", true},
        {"dois pontos no nome", "a..b", true},
        {"4096 letras a", strings.Repeat("a", 4096), true},
        {"4096 letras é", strings.Repeat("é", 4096), true},
        {"texto vazio", "", false},
        {"4097 letras a", strings.Repeat("a", 4097), false},
        {"barra no início", "/etc/senha", false},
        {"barra no final", "docs/", false},
        {"trecho vazio", "docs//a.txt", false},
        {"ponto no início", "./a.txt", false},
        {"ponto no meio", "a/./b", false},
        {"dois pontos no início", "../a.txt", false},
        {"dois pontos no meio", "a/../b", false},
        {"dois pontos no final", "a/..", false},
        {"barra invertida", `a\b.txt`, false},
        {"negócio do Windows", `C:\x`, false},
        {"quebra de linha", "a\nb", false},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := ValidFilePath(tt.input)

            if got != tt.want {
                t.Errorf(
                    "ValidFilePath(%q) = %v; want %v",
                    tt.input,
                    got,
                    tt.want,
                )
            }
        })
    }
}


func TestValidateFiles(t *testing.T) {
    validTime := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

    validHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

    tests := []struct {
        name       string
        files      []FileEntry
        wantError  bool
        wantText   string
        notContain string
    }{
        {
            name:      "lista nil",
            files:     nil,
            wantError: false,
        },
        {
            name:      "lista vazia",
            files:     []FileEntry{},
            wantError: false,
        },
        {
            name: "três arquivos válidos",
            files: []FileEntry{
                {Path: "a.txt", Size: 100, ModTime: validTime, Hash: validHash},
                {Path: "b.txt", Size: 0, ModTime: validTime, Hash: validHash},
                {Path: "docs/c.txt", Size: 200, ModTime: validTime, Hash: validHash},
            },
            wantError: false,
        },
        {
            name: "maiúsculas e minúsculas diferentes",
            files: []FileEntry{
                {Path: "Ana.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "ana.txt", Size: 10, ModTime: validTime, Hash: validHash},
            },
            wantError: false,
        },
        {
            name: "caminho inválido na posição 1",
            files: []FileEntry{
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "../x", Size: 10, ModTime: validTime, Hash: validHash},
            },
            wantError: true,
            wantText: "files[1]: invalid path",
            notContain: "../x",
        },
        {
            name: "tamanho negativo na posição 0",
            files: []FileEntry{
                {Path: "a.txt", Size: -1, ModTime: validTime, Hash: validHash},
            },
            wantError: true,
            wantText: "files[0]: invalid size",
            notContain: "-1",
        },
        {
            name: "data zero na posição 1",
            files: []FileEntry{
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "b.txt", Size: 10, ModTime: time.Time{}, Hash: validHash},
            },
            wantError: true,
            wantText: "files[1]: invalid mod_time",
        },
        {
            name: "hash em maiúsculas",
            files: []FileEntry{
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: strings.ToUpper(validHash)},
            },
            wantError: true,
            wantText: "files[0]: invalid hash",
            notContain: strings.ToUpper(validHash),
        },
        {
            name: "caminho duplicado nas posições 0 e 2",
            files: []FileEntry{
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "b.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: validHash},
            },
            wantError: true,
            wantText: "files[2]: duplicate path",
        },
        {
            name: "caminho e hash inválidos",
            files: []FileEntry{
                {Path: "../x", Size: 10, ModTime: validTime, Hash: "INVALID"},
            },
            wantError: true,
            wantText: "files[0]: invalid path",
            notContain: "../x",
        },
        {
            name: "data zero e caminho duplicado",
            files: []FileEntry{
                {Path: "a.txt", Size: 10, ModTime: validTime, Hash: validHash},
                {Path: "a.txt", Size: 10, ModTime: time.Time{}, Hash: validHash},
            },
            wantError: true,
            wantText: "files[1]: invalid mod_time",
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            err := ValidateFiles(tt.files)

            if !tt.wantError {
                if err != nil {
                    t.Errorf("ValidateFiles() unexpected error: %v", err)
                }
                return
            }

            if err == nil {
                t.Fatal("ValidateFiles() expected an error, got nil")
            }

            if !errors.Is(err, ErrInvalidInput) {
                t.Errorf("expected ErrInvalidInput, got: %v", err)
            }

            if !strings.Contains(err.Error(), tt.wantText) {
                t.Errorf(
                    "error message = %q; want it to contain %q",
                    err.Error(),
                    tt.wantText,
                )
            }

            if tt.notContain != "" && strings.Contains(err.Error(), tt.notContain) {
                t.Errorf(
                    "error message must not contain invalid value %q",
                    tt.notContain,
                )
            }
        })
    }
}

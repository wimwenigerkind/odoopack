package ui

import (
	"fmt"
	"os"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"golang.org/x/term"
)

var (
	successStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	warnStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	infoStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	mutedStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	headingStyle = lipgloss.NewStyle().Bold(true)
	accentStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
)

func Success(format string, a ...any) {
	write(successStyle.Render("✓") + " " + fmt.Sprintf(format, a...))
}

func Error(format string, a ...any) {
	writeErr(errorStyle.Render("✗") + " " + fmt.Sprintf(format, a...))
}

func Warn(format string, a ...any) {
	write(warnStyle.Render("!") + " " + fmt.Sprintf(format, a...))
}

func Info(format string, a ...any) {
	write(infoStyle.Render("›") + " " + fmt.Sprintf(format, a...))
}

// Notice is Info on stderr, for prompts that must stay out of piped output.
func Notice(format string, a ...any) {
	writeErr(infoStyle.Render("›") + " " + fmt.Sprintf(format, a...))
}

func Println(a ...any) { write(a...) }

func Printf(format string, a ...any) { _, _ = lipgloss.Fprintf(os.Stdout, format, a...) }

func Heading(s string) string { return headingStyle.Render(s) }

func Muted(s string) string { return mutedStyle.Render(s) }

func Accent(s string) string { return accentStyle.Render(s) }

func Table(headers []string, rows [][]string) string {
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(mutedStyle).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return headingStyle.Padding(0, 1)
			}
			return lipgloss.NewStyle().Padding(0, 1)
		}).
		String()
}

func IsTTY() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
}

// write and writeErr drop the colors the output cannot show, such as on a pipe
// or with NO_COLOR. They take os.Stdout on every call, so that a redirection
// takes effect, and ignore write errors like fmt.Println.
func write(a ...any) { _, _ = lipgloss.Fprintln(os.Stdout, a...) }

func writeErr(a ...any) { _, _ = lipgloss.Fprintln(os.Stderr, a...) }

package prompt

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/fatih/color"
	"github.com/manifoldco/promptui"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/clio"
)

// ErrAbortAction indicates that the user did not confirm an action
type ErrAbortAction struct {
	Message string
	Err     error
}

func (e ErrAbortAction) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("User did not confirm action. %s. %s", e.Message, e.Err)
	}
	return fmt.Sprintf("User did not confirm action. %s", e.Message)
}

// ErrCancelAll cancel all operations
var ErrCancelAll = errors.New("cancel all")

// ConfirmResult confirm result
type ConfirmResult int

const (
	// ConfirmYesToAll user has selected yes to current and all future operations
	ConfirmYesToAll ConfirmResult = iota + 1

	// ConfirmYes user has selected yes to current operation
	ConfirmYes

	// ConfirmNo user has selected no to current operation
	ConfirmNo

	// ConfirmNoToAll user has selected no to current and all future operations
	ConfirmNoToAll
)

func (c ConfirmResult) String() string {
	return [...]string{"", "a", "y", "n", "l"}[c]
}

// FromString returns the result which belongs to the name, or the current value if the name is unknown.
// Don't use it for the answer of a user, as a typo must not count as an answer, see parseConfirmAnswer
func (c ConfirmResult) FromString(name string) ConfirmResult {
	if v, err := parseConfirmAnswer(name, c); err == nil {
		return v
	}
	return c
}

// parseConfirmAnswer reads the answer of a user. The letter case and surrounding spaces are ignored,
// and an empty answer is the default answer. An unknown answer is an error
func parseConfirmAnswer(answer string, defaultAnswer ConfirmResult) (ConfirmResult, error) {
	answer = strings.TrimSpace(answer)
	switch strings.ToLower(answer) {
	case "":
		return defaultAnswer, nil
	case "a", "yestoall":
		return ConfirmYesToAll, nil
	case "y", "yes":
		return ConfirmYes, nil
	case "n", "no":
		return ConfirmNo, nil
	case "l", "notoall":
		return ConfirmNoToAll, nil
	}
	return 0, fmt.Errorf("unknown answer %q: enter y, a, n or l", answer)
}

// validateConfirmAnswer is the survey validator which asks again after an unknown answer
func validateConfirmAnswer(answer any) error {
	text, ok := answer.(string)
	if !ok {
		return fmt.Errorf("unexpected type of answer: %T", answer)
	}
	_, err := parseConfirmAnswer(text, ConfirmNo)
	return err
}

// PromptMultiLine prompts for a confirmation, and asks again until the answer is known.
// It returns the answer as it was typed, or the default value if the user only pressed enter
func PromptMultiLine(in *os.File, out *os.File, stderr io.Writer, prefix, message, defaultValue string) (string, error) {
	name := ""
	faint := color.New(color.Faint)
	prompt := &survey.Input{
		Default: defaultValue,
		Message: "Confirm " + prefix + "\n" + message + faint.Sprintf("\n[y] Yes  [a] Yes to All  [n] No  [l] No to All"),
		// Suggest: func(toComplete string) []string {
		// 	return []string{"Yes", "YesToAll", "No", "NoToAll"}
		// },
	}

	err := survey.AskOne(prompt, &name, survey.WithValidator(validateConfirmAnswer), survey.WithStdio(in, out, stderr))

	return name, err
}

// PromptSingleLine prompt on a single line
func PromptSingleLine(in *os.File, out *os.File, stderr io.Writer, prefix, message, defaultValue string) (string, error) {
	prompt := promptui.Prompt{
		Stdin:       in,
		Stdout:      os.Stderr,
		Default:     defaultValue,
		HideEntered: true,
		Label:       message,
		IsConfirm:   true,
		Validate: func(s string) error {
			if s == "" {
				return nil
			}
			s = strings.TrimSpace(strings.ToLower(s))
			if s == "y" || s == "n" || s == "a" || s == "l" {
				return nil
			}
			return fmt.Errorf("Invalid option")
		},
		Templates: &promptui.PromptTemplates{
			Valid:   fmt.Sprintf("%v {{ . }}? {{ \"[y] Yes [a] Yes to All [n] No. Default is '%s'\" | faint }}: ", promptui.IconGood, strings.ToLower(defaultValue)),
			Invalid: fmt.Sprintf("%v {{ . }}? {{ \"[y] Yes [a] Yes to All [n] No. Default is '%s'\" | faint }}: ", promptui.IconBad, strings.ToLower(defaultValue)),
			Confirm: fmt.Sprintf("%v {{ . }}? {{ \"[y] Yes [a] Yes to All [n] No. Default is '%s'\" | faint }}: ", promptui.IconInitial, strings.ToLower(defaultValue)),
		},
	}
	return prompt.Run()
}

// Confirm prompts for a confirmation from the user
func Confirm(prefix, label string, target, defaultValue string, force bool) (ConfirmResult, error) {
	if force {
		return ConfirmYesToAll, nil
	}
	message := ""

	if target != "" {
		message += fmt.Sprintf("%s on %s", label, target)
	} else {
		message += label
	}

	stdIn := clio.GetTTYStdin()
	value, err := PromptMultiLine(stdIn, os.Stderr, os.Stderr, prefix, message, defaultValue)

	// detect control-c
	if err != nil {
		return ConfirmNoToAll, &ErrAbortAction{
			Message: message,
			Err:     ErrCancelAll,
		}
	}

	confirmValue, err := parseConfirmAnswer(value, ConfirmNo.FromString(defaultValue))
	if err != nil {
		// the prompt only returns known answers, but never go ahead with an unknown one
		return ConfirmNo, &ErrAbortAction{
			Message: message,
			Err:     err,
		}
	}

	// yes or yes to all
	if confirmValue == ConfirmYes || confirmValue == ConfirmYesToAll {
		return confirmValue, nil
	}

	// no to all (hidden option)
	if confirmValue == ConfirmNoToAll {
		return ConfirmNoToAll, &ErrAbortAction{
			Message: message,
			Err:     ErrCancelAll,
		}
	}

	// everything else
	return confirmValue, &ErrAbortAction{
		Message: message,
	}
}

func Select(message string, options []string, defaultOption string) (string, error) {
	if !clio.IsInteractiveTerminal(os.Stderr) {
		// Can't prompt user, so return the default option (without its description)
		value, _, _ := strings.Cut(defaultOption, "\t")
		return value, nil
	}
	descriptions := make(map[string]string, 0)
	for _, opt := range options {
		name, desc, _ := strings.Cut(opt, "\t")
		descriptions[name] = desc
	}

	prompter := &survey.Select{
		Message: message,
		Options: options,
		Default: defaultOption,
		Description: func(value string, index int) string {
			if desc, ok := descriptions[value]; ok {
				return desc
			}
			return ""
		},
	}

	response := ""
	err := survey.AskOne(prompter, &response, survey.WithValidator(survey.Required), survey.WithStdio(clio.GetTTYStdin(), os.Stderr, os.Stderr))

	if err != nil {
		return "", err
	}

	value, _, _ := strings.Cut(response, "\t")
	return value, err
}

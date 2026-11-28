package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var criterionPattern = regexp.MustCompile(`AC-(\d+)`)

// NotDoneError lists the acceptance criteria that have no passing evidence line in notes.md.
type NotDoneError struct {
	Missing []string
}

func (e *NotDoneError) Error() string {
	return fmt.Sprintf("not done: notes.md has no '<AC>: pass — <evidence>' line for %s", strings.Join(e.Missing, ", "))
}

// DoneGate checks that every AC-n mentioned in dir/spec.md has a line in dir/notes.md like
// "- AC-n: pass — <evidence>". No spec.md means there's nothing to gate.
func DoneGate(dir string) error {
	spec, err := os.ReadFile(filepath.Join(dir, "spec.md"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	notes, err := os.ReadFile(filepath.Join(dir, "notes.md"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var missing []string
	for _, n := range criteria(string(spec)) {
		line := regexp.MustCompile(`(?m)^[ \t]*([-*][ \t]+)?AC-0*` + strconv.Itoa(n) + `:[ \t]*pass[ \t]*[-:—–][ \t]*\S`)
		if !line.Match(notes) {
			missing = append(missing, "AC-"+strconv.Itoa(n))
		}
	}
	if len(missing) > 0 {
		return &NotDoneError{Missing: missing}
	}
	return nil
}

// criteria returns the distinct criterion numbers mentioned in a spec, in numeric order.
func criteria(spec string) []int {
	var nums []int
	for _, m := range criterionPattern.FindAllStringSubmatch(spec, -1) {
		n, err := strconv.Atoi(m[1])
		if err == nil && !slices.Contains(nums, n) {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	return nums
}

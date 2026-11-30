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

// criterionPattern matches a list item that defines a criterion ("- **AC-3:** …", "- **AC-3**: …" or
// "- AC-3: …"), not a line that only mentions one, such as "spec AC-14" or "AC-1..25".
var criterionPattern = regexp.MustCompile(`(?m)^[ \t]*[-*][ \t]+(?:\*\*)?AC-(\d+)(?:\*\*)?:`)

// ErrNoCriteria marks a spec.md that defines no criteria, so there's nothing to show evidence for.
var ErrNoCriteria = errors.New("spec.md defines no criteria; add at least one '- **AC-1:** …'")

// NotDoneError lists the acceptance criteria that have no passing evidence line in notes.md.
type NotDoneError struct {
	Missing []string
}

func (e *NotDoneError) Error() string {
	return fmt.Sprintf("not done: notes.md has no '<AC>: pass — <evidence>' line for %s", strings.Join(e.Missing, ", "))
}

// DoneGate checks that every AC-n defined in dir/spec.md has a line in dir/notes.md like
// "- AC-n: pass — <evidence>". No spec.md (as for a lead) means there's nothing to gate, but a spec.md
// that defines no criteria is refused, since a worker's spec starts out as a title only.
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
	defined := criteria(string(spec))
	if len(defined) == 0 {
		return ErrNoCriteria
	}
	var missing []string
	for _, n := range defined {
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

// criteria returns the distinct criterion numbers defined in a spec, in numeric order.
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

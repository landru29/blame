package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/go-git/go-git/v6/storage/memory"
	"github.com/pkg/errors"
	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
)

type Diff struct {
	From          plumbing.Hash
	To            plumbing.Hash
	AuthorEmail   string
	ImpactedFiles int
	AddedLines    int
	DeletedLines  int
	When          time.Time
}

type DiffSet []Diff

func (d DiffSet) String() string {
	out := map[string][]int{}

	for _, dif := range d {
		if _, ok := out[dif.AuthorEmail]; !ok {
			out[dif.AuthorEmail] = []int{0, 0, 0}
		}

		out[dif.AuthorEmail][0] += dif.ImpactedFiles
		out[dif.AuthorEmail][1] += dif.AddedLines
		out[dif.AuthorEmail][2] += dif.DeletedLines

	}

	str := []string{}

	for email, stats := range out {
		str = append(str, email+": "+strings.Join([]string{
			fmt.Sprintf("Impacted files: %d", stats[0]),
			fmt.Sprintf("Added lines: %d", stats[1]),
			fmt.Sprintf("Deleted lines: %d", stats[2]),
		}, ", "))
	}

	return strings.Join(str, "\n")
}

func process(gitURL string) (DiffSet, error) {
	repo, err := git.Clone(memory.NewStorage(), nil, &git.CloneOptions{
		URL: gitURL,
		// Progress: os.Stdout,
	})
	if err != nil {
		return nil, errors.WithMessage(err, "failed to clone repository")
	}

	ref, err := repo.Head()
	if err != nil {
		return nil, errors.WithMessage(err, "failed to get repository head")
	}

	commitIterator, err := repo.Log(&git.LogOptions{From: ref.Hash()})
	if err != nil {
		return nil, errors.WithMessage(err, "failed to get commit log")
	}

	diffs := []Diff{
		{From: ref.Hash()},
	}

	index := int64(0)

	err = commitIterator.ForEach(func(commit *object.Commit) error {
		if ref.Hash() == commit.Hash {
			return nil
		}

		diffs[index].To = commit.Hash
		diffs[index].AuthorEmail = commit.Author.Email
		diffs = append(diffs, Diff{From: commit.Hash})
		index++

		return nil
	})
	if err != nil {
		return nil, errors.WithMessage(err, "failed to iterate over commits")
	}

	diffs = diffs[:index]

	bar := progressbar.Default(index-1, "Processing commits")
	for index, diff := range diffs {
		bar.Add(1)
		commitA, err := repo.CommitObject(diff.From)
		if err != nil {
			return nil, errors.WithMessagef(err, "failed to get commit object for hash %s", diff.From)
		}

		diffs[index].When = commitA.Author.When

		commitB, err := repo.CommitObject(diff.To)
		if err != nil {
			return nil, errors.WithMessagef(err, "failed to get commit object for hash %s", diff.To)
		}

		treeA, err := commitA.Tree()
		if err != nil {
			return nil, errors.WithMessagef(err, "failed to get tree for commit %s", diff.From)
		}
		treeB, err := commitB.Tree()
		if err != nil {
			return nil, errors.WithMessagef(err, "failed to get tree for commit %s", diff.To)
		}

		changes, err := object.DiffTree(treeA, treeB)
		if err != nil {
			return nil, errors.WithMessagef(err, "failed to calculate diff for commits %s and %s", diff.From, diff.To)
		}

		for _, change := range changes {
			diffs[index].ImpactedFiles++

			patch, err := change.Patch()
			if err != nil {
				return nil, errors.WithMessage(err, "failed to get patch for change")
			}

			lines := strings.Split(patch.String(), "\n")
			for _, line := range lines {
				if strings.HasPrefix(line, "+") {
					diffs[index].AddedLines++
				}

				if strings.HasPrefix(line, "-") {
					diffs[index].DeletedLines++
				}
			}
		}
	}

	return diffs, nil
}

func main() {
	rootCmd := &cobra.Command{
		Use:   "blame [git-url]",
		Short: "statistics about git commits",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			diffs, err := process(args[0])
			if err != nil {
				return err
			}

			println(diffs.String())
			return nil
		},
	}

	err := rootCmd.Execute()
	if err != nil {
		panic(err)
	}
}

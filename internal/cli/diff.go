package cli

import (
	"github.com/shipquiz/shipquiz/internal/gitx"
	"github.com/shipquiz/shipquiz/internal/quiz"
)

// diffForQuiz is the change a manual quiz asks about. A push the hook held
// for lack of a terminal comes first, so passing here lets that push through.
// held reports whether that's what was picked.
func diffForQuiz() (diff quiz.Diff, held bool, err error) {
	if root, rootErr := gitx.Root(); rootErr == nil {
		if refs, ok := quiz.HeldPush(root); ok {
			diff, err = quiz.PushDiff(refs)
			if err == nil && !diff.Empty() {
				return diff, true, nil
			}
		}
	}
	diff, err = quiz.WorkingDiff()
	return diff, false, err
}

func parsePush(raw string) []quiz.Ref {
	return quiz.ParsePushRefs(raw)
}

func pushDiff(raw string) (quiz.Diff, error) {
	return quiz.PushDiff(quiz.ParsePushRefs(raw))
}

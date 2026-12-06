package resolve

import (
	"github.com/zfslalala/cmt/internal/git"
)

// writeFile 把合并结果写回工作区并暂存（git add）。
func (s *Session) writeFile(f *FileState, lines []string) error {
	if err := git.WriteWorkingFile(s.Dir, f.Path, JoinLinesEOL(lines, f.CRLF)); err != nil {
		return err
	}
	return git.StageFile(s.Dir, f.Path)
}

// restoreMarkers 把文件还原成带冲突标记的状态。
func (s *Session) restoreMarkers(f *FileState) error {
	return git.RestoreConflictMarkers(s.Dir, f.Path)
}

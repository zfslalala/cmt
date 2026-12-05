package git

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ConflictFile 描述一个合并冲突文件。
//
// Binary 为 true 表示内容不是可处理的文本（含 NUL 字节），
// 这类文件不送模型、也不在界面上做三栏合并，交给人工。
type ConflictFile struct {
	Path   string
	Binary bool
	// Reason 非空表示该冲突不适合自动处理（二进制、增删冲突等），直接给人工。
	Reason string
	// Manual 为 true 表示只能人工处理：不送模型，界面上只做整文件选择。
	Manual bool
	// 下面三份内容是读取时顺手带出来的，避免调用方再执行一次 git 读取。
	BaseContent   []byte
	OursContent   []byte
	TheirsContent []byte
}

// ConflictedFiles 返回 dir 所在工作树中处于冲突状态（stage 未合并）的文件。
// dir 为空表示当前目录；结果按路径排序，便于稳定输出。
func ConflictedFiles(dir string) ([]ConflictFile, error) {
	output, err := runGitInDir(dir, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, fmt.Errorf("列出冲突文件失败: %w", err)
	}

	var paths []string
	for _, path := range strings.Split(output, "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}

	// 所有文件的三方内容用一次 git cat-file --batch 取回（整个现场一个进程）。
	stages, err := conflictStagesBatch(dir, paths)
	if err != nil {
		return nil, err
	}
	files := make([]ConflictFile, len(paths))
	for i, path := range paths {
		files[i] = readConflictFile(path, stages[i])
	}
	return files, nil
}

// readConflictFile 根据已读取的三方内容判定该冲突的处理方式。
func readConflictFile(path string, stages [3][]byte) ConflictFile {
	cf := ConflictFile{Path: path}
	base, ours, theirs := stages[0], stages[1], stages[2]
	if looksBinary(base) || looksBinary(ours) || looksBinary(theirs) {
		cf.Binary = true
		cf.Reason = "二进制文件"
	} else if len(ours) == 0 || len(theirs) == 0 {
		// 一侧被删除：三方合并没有意义，也容易被模型编坏。
		cf.Reason = "一侧删除了该文件"
	}
	cf.Manual = cf.Binary || cf.Reason != ""
	cf.BaseContent, cf.OursContent, cf.TheirsContent = base, ours, theirs
	return cf
}

func looksBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}

// ConflictThreeWay 读取某冲突文件的 base(:1)、ours(:2)、theirs(:3) 三个版本。
// 某一段不存在（该侧新增或删除）时返回空切片而不是错误。
func ConflictThreeWay(dir, path string) (base, ours, theirs []byte, err error) {
	all, err := conflictStagesBatch(dir, []string{path})
	if err != nil {
		return nil, nil, nil, err
	}
	if len(all) != 1 {
		return nil, nil, nil, fmt.Errorf("读取 %s 的三方内容失败: 结果数量不符", path)
	}
	return all[0][0], all[0][1], all[0][2], nil
}

// conflictStagesBatch 用一次 git cat-file --batch 取回所有冲突文件的
// :1: :2: :3: 三份内容（按 paths 顺序返回）。
// 原先每个文件要跑 6 次 git（每 stage 两次），再后来是每文件一次；
// 现在整个合并现场只起一个进程。
func conflictStagesBatch(dir string, paths []string) ([][3][]byte, error) {
	result := make([][3][]byte, len(paths))
	if len(paths) == 0 {
		return result, nil
	}

	var sb strings.Builder
	for _, path := range paths {
		for stage := 1; stage <= 3; stage++ {
			sb.WriteString(fmt.Sprintf(":%d:%s\n", stage, path))
		}
	}
	out, err := runGitInDirInput(dir, sb.String(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}

	reader := bufio.NewReader(strings.NewReader(out))
	for fi := range paths {
		for stage := 0; stage < 3; stage++ {
			header, readErr := reader.ReadString('\n')
			if readErr != nil {
				return nil, fmt.Errorf("读取 %s 的 stage %d 失败: %w", paths[fi], stage+1, readErr)
			}
			fields := strings.Fields(strings.TrimSpace(header))
			if len(fields) >= 2 && fields[len(fields)-1] == "missing" {
				continue
			}
			if len(fields) < 3 {
				return nil, fmt.Errorf("解析 %s 的 stage %d 输出失败: %s", paths[fi], stage+1, strings.TrimSpace(header))
			}
			size, convErr := strconv.Atoi(fields[len(fields)-1])
			if convErr != nil {
				return nil, fmt.Errorf("解析 %s 的 stage %d 大小失败: %w", paths[fi], stage+1, convErr)
			}
			buf := make([]byte, size)
			if _, readErr := io.ReadFull(reader, buf); readErr != nil {
				return nil, fmt.Errorf("读取 %s 的 stage %d 内容失败: %w", paths[fi], stage+1, readErr)
			}
			result[fi][stage] = buf
			if _, skipErr := reader.ReadByte(); skipErr != nil && !errors.Is(skipErr, io.EOF) {
				return nil, fmt.Errorf("读取 %s 的 stage %d 分隔符失败: %w", paths[fi], stage+1, skipErr)
			}
		}
	}
	return result, nil
}

// conflictStage 读取 index 中某个 stage 的内容；stage 不存在时返回 nil。
func conflictStage(dir, path string, stage int) ([]byte, error) {
	spec := fmt.Sprintf(":%d:%s", stage, path)
	// 先问 git 这个 stage 在不在，避免靠错误文本猜测（一侧删除文件时该 stage 不存在）。
	if _, err := runGitInDir(dir, "cat-file", "-e", spec); err != nil {
		return nil, nil
	}
	output, err := runGitInDir(dir, "show", spec)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 的 stage %d 失败: %w", path, stage, err)
	}
	return []byte(output), nil
}

// MergeHeadBranch 返回正在被合并进来的分支名；取不到时返回 MERGE_HEAD 的短 SHA。
func MergeHeadBranch(dir string) (string, error) {
	if !MergeInProgress(dir) {
		return "", fmt.Errorf("当前没有进行中的合并")
	}
	if out, err := runGitInDir(dir, "name-rev", "--name-only", "--refs=refs/heads/*", "MERGE_HEAD"); err == nil {
		if name := strings.TrimSpace(out); name != "" && name != "undefined" {
			return name, nil
		}
	}
	out, err := runGitInDir(dir, "rev-parse", "--short", "MERGE_HEAD")
	if err != nil {
		return "", fmt.Errorf("读取 MERGE_HEAD 失败: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// MergeInProgress 判断 dir 是否处于 merge 进行中（MERGE_HEAD 存在）。
func MergeInProgress(dir string) bool {
	_, err := runGitInDir(dir, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

// WriteWorkingFile 把合并结果写回工作区文件（自动创建缺失的父目录）。
func WriteWorkingFile(dir, path string, content []byte) error {
	target := path
	if dir != "" {
		target = filepath.Join(dir, path)
	}
	if parent := filepath.Dir(target); parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", parent, err)
		}
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	return nil
}

// StageFile 把单个文件加入暂存区（解决冲突后必须做）。
func StageFile(dir, path string) error {
	if _, err := runGitInDir(dir, "add", "--", path); err != nil {
		return fmt.Errorf("暂存 %s 失败: %w", path, err)
	}
	return nil
}

// CheckoutStage 让工作区里的文件整份采用某一侧（ours/:2: 或 theirs/:3:）。
// 二进制等无法做三栏合并的冲突只能走这条路。
func CheckoutStage(dir, path string, ours bool) error {
	side := "--theirs"
	if ours {
		side = "--ours"
	}
	if _, err := runGitInDir(dir, "checkout", side, "--", path); err != nil {
		return fmt.Errorf("采用 %s 版本的 %s 失败: %w", side, path, err)
	}
	return nil
}

// RestoreConflictMarkers 把某个文件还原成带冲突标记的状态，
// 用于用户拒绝 AI 结果、改回人工处理。
func RestoreConflictMarkers(dir, path string) error {
	if _, err := runGitInDir(dir, "checkout", "--conflict=merge", "--", path); err != nil {
		return fmt.Errorf("还原 %s 的冲突标记失败: %w", path, err)
	}
	return nil
}

// AbortMergeIn 回滚 dir 中尚未完成的合并。
func AbortMergeIn(dir string) error {
	if _, err := runGitInDir(dir, "merge", "--abort"); err != nil {
		return fmt.Errorf("回滚合并失败: %w", err)
	}
	return nil
}

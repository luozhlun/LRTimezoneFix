package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func repairFile(exifTool string, candidate *analysisResult, stamp string, repairedAt time.Time) (err error) {
	return repairFileWithRunner(directExifToolRunner{exifTool: exifTool}, candidate, stamp, repairedAt)
}

func repairFileWithRunner(runner exifToolCommandRunner, candidate *analysisResult, stamp string, repairedAt time.Time) (err error) {
	file := candidate.File
	// Lightroom may have written new dates, GPS or comments since the scan.
	// Reuse this read as the pre-write image check for the selected JPEGs.
	before, err := readMetadataWithRunner(runner, file)
	if err != nil {
		return fmt.Errorf("修复前读取失败：%w", err)
	}
	scanned := candidate.Meta
	if scanned.ImageDataHash == "" {
		scanned.ImageDataHash = before.ImageDataHash
	}
	if scanned != before {
		return fmt.Errorf("扫描后元数据已变化，未写入。请重新扫描")
	}
	if !isXMP(file) && before.ImageDataHash == "" {
		return fmt.Errorf("无法验证 JPEG 图像数据，未写入")
	}
	backupDir := filepath.Join(filepath.Dir(file), backupPrefix+stamp)
	backupPath := filepath.Join(backupDir, filepath.Base(file))

	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return fmt.Errorf("无法创建备份目录：%w", err)
	}
	sourceHash, err := fileSHA256(file)
	if err != nil {
		return fmt.Errorf("无法计算原文件 SHA-256：%w", err)
	}
	if err := copyFileExact(file, backupPath); err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("备份文件已存在，拒绝覆盖：%s", backupPath)
		}
		return fmt.Errorf("备份失败：%w", err)
	}
	backupHash, err := fileSHA256(backupPath)
	if err != nil || sourceHash != backupHash {
		return fmt.Errorf("备份 SHA-256 验证失败")
	}
	if err := appendBackupLogEntry(backupDir, file, backupPath, sourceHash, *candidate, repairedAt); err != nil {
		return fmt.Errorf("无法写入备份日志：%w", err)
	}

	defer func() {
		if err == nil {
			return
		}
		status := "FAILED_AND_RESTORED"
		if restoreErr := copyFile(backupPath, file, os.O_TRUNC); restoreErr != nil {
			err = fmt.Errorf("%v；自动恢复也失败：%w；请手动使用备份 %s", err, restoreErr, backupPath)
			status = "FAILED_RESTORE_ERROR"
		} else {
			restoredHash, hashErr := fileSHA256(file)
			if hashErr != nil || restoredHash != sourceHash {
				err = fmt.Errorf("%v；自动恢复后的 SHA-256 验证失败；请手动使用备份 %s", err, backupPath)
				status = "FAILED_RESTORE_HASH_ERROR"
			} else {
				err = fmt.Errorf("%w。已从备份恢复", err)
			}
		}
		_ = appendBackupLogResult(backupDir, file, status, err.Error(), time.Now())
	}()

	marker := buildAuditMarker(*candidate, repairedAt)
	comment := appendAuditMarker(candidate.Meta.UserComment, marker)
	target := candidate.TargetLocal + candidate.TargetOffset
	args := []string{
		"-overwrite_original_in_place",
		"-P",
		"-use", "MWG",
		"-MWG:DateTimeOriginal=" + target,
		"-MWG:CreateDate=" + target,
		"-EXIF:UserComment=" + comment,
		"-Photoshop:IPTCDigest=new",
	}
	if isXMP(file) {
		args = []string{
			"-overwrite_original_in_place", "-P",
			"-XMP-x:XMPToolkit<XMP-x:XMPToolkit",
			"-XMP-exif:DateTimeOriginal=" + target,
			"-XMP-xmp:CreateDate=" + target,
			"-XMP-photoshop:DateCreated=" + target,
		}
	}
	if candidate.State == stateMarkerMaintenance {
		args = []string{"-overwrite_original_in_place", "-P", "-Photoshop:IPTCDigest=new"}
	}
	_, stderr, writeErr := runner.RunFiles(filepath.Dir(file), []string{filepath.Base(file)}, args...)
	if writeErr != nil {
		return fmt.Errorf("ExifTool 写入失败：%v；%s", writeErr, strings.TrimSpace(stderr))
	}

	after, err := readMetadataWithRunner(runner, file)
	if err != nil {
		return fmt.Errorf("写后读取失败：%w", err)
	}
	plan := *candidate
	plan.Meta = before
	if err := verifyRepair(plan, after, marker); err != nil {
		return err
	}
	detail := "元数据、摘要和 JPEG 图像数据验证通过"
	if isXMP(file) {
		detail = "XMP 三个拍摄时间字段验证通过；请在 Lightroom 中从文件读取元数据"
	}
	if err := appendBackupLogResult(backupDir, file, "REPAIR_VERIFIED", detail, time.Now()); err != nil {
		return fmt.Errorf("无法更新备份日志：%w", err)
	}

	candidate.Meta = after
	return nil
}

func appendBackupLogEntry(backupDir, sourcePath, backupPath string, sourceHash [32]byte, candidate analysisResult, batchTime time.Time) error {
	logPath := filepath.Join(backupDir, "LRTimezoneFix_Backup.log")
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	var text strings.Builder
	if info.Size() == 0 {
		fmt.Fprintf(&text, "LRTimezoneFix Backup Log\nLogFormat=1\nToolVersion=%s\nBatchTime=%s\nPurpose=修复 Lightroom JPG / XMP 的时区残留；本目录保存修改前原文件。\nRestore=如需恢复，请关闭可能占用照片的软件，将备份文件复制回 OriginalPath 并覆盖。\n\n", version, batchTime.Format(time.RFC3339))
	}
	fmt.Fprintf(&text, "[Backup]\nFileName=%s\nOriginalPath=%s\nBackupPath=%s\nOriginalSHA256=%x\nSourceOffset=%s\nTargetOffset=%s\nWallShift=%s\nTargetLocal=%s\nBackupState=VERIFIED\n\n",
		filepath.Base(sourcePath), sourcePath, backupPath, sourceHash, candidate.SourceOffset, candidate.TargetOffset, formatSignedMinutes(candidate.ShiftMinutes), candidate.TargetLocal)
	if _, err := file.WriteString(text.String()); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func appendBackupLogResult(backupDir, sourcePath, status, detail string, at time.Time) error {
	logPath := filepath.Join(backupDir, "LRTimezoneFix_Backup.log")
	file, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	detail = strings.NewReplacer("\r", " ", "\n", " ").Replace(detail)
	_, writeErr := fmt.Fprintf(file, "[Result]\nFileName=%s\nStatus=%s\nTime=%s\nDetail=%s\n\n", filepath.Base(sourcePath), status, at.Format(time.RFC3339), detail)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// Compare at the same whole-second precision as Lightroom clock inference.
func (r analysisResult) utcTimes() (string, string) {
	format := func(value string) string {
		if instant, ok := parseGPSDateTime(value); ok {
			return instant.UTC().Format("2006-01-02 15:04:05")
		}
		return ""
	}
	return format(r.Meta.CreateDate + r.Meta.OffsetTimeDigitized), format(r.TargetLocal + r.TargetOffset)
}

func (r analysisResult) utcPreserved() string {
	before, after := r.utcTimes()
	if before == "" || after == "" {
		return "unknown"
	}
	if before != after {
		return "no"
	}
	return "yes"
}

func buildAuditMarker(candidate analysisResult, repairedAt time.Time) string {
	return fmt.Sprintf(
		"%s action=%s; from=%s; to=%s; wall-shift=%s; utc-preserved=%s; normalized=DateTimeOriginal,CreateDate; version=%s; repaired-at=%s",
		auditPrefix,
		defaultMarker,
		candidate.SourceOffset,
		candidate.TargetOffset,
		formatSignedMinutes(candidate.ShiftMinutes),
		candidate.utcPreserved(),
		version,
		repairedAt.Format("2006-01-02T15:04:05Z07:00"),
	)
}

func appendAuditMarker(existing, marker string) string {
	if strings.Contains(existing, marker) {
		return existing
	}
	if strings.TrimSpace(existing) == "" {
		return marker
	}
	return strings.TrimRight(existing, "\r\n") + "\n" + marker
}

func formatSignedMinutes(minutes int) string {
	sign := "+"
	if minutes < 0 {
		sign = "-"
		minutes = -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

func verifyRepair(before analysisResult, after metadata, marker string) error {
	if isXMP(before.File) {
		return verifyXMPRepair(before, after)
	}
	if after.IPTCDigest == "" || after.CurrentIPTCDigest == "" || !strings.EqualFold(after.IPTCDigest, after.CurrentIPTCDigest) {
		return fmt.Errorf("验证失败：IPTC 摘要未同步")
	}
	if before.Meta.ImageDataHash == "" || after.ImageDataHash != before.Meta.ImageDataHash {
		return fmt.Errorf("验证失败：JPEG 图像数据发生变化")
	}
	if before.State == stateMarkerMaintenance {
		after.IPTCDigest = before.Meta.IPTCDigest
		if after != before.Meta {
			return fmt.Errorf("验证失败：刷新摘要时其他元数据发生变化")
		}
		return nil
	}
	dto, err := parseExifDate(firstNonEmpty(after.SubSecDateTimeOriginal, after.DateTimeOriginal))
	if err != nil {
		return fmt.Errorf("验证失败：%w", err)
	}
	create, err := parseExifDate(firstNonEmpty(after.SubSecCreateDate, after.CreateDate))
	if err != nil {
		return fmt.Errorf("验证失败：%w", err)
	}
	expected, err := parseExifDate(before.TargetLocal)
	if err != nil {
		return fmt.Errorf("内部目标日期无效：%w", err)
	}
	if !dto.Time.Equal(expected.Time) || !create.Time.Equal(expected.Time) {
		return fmt.Errorf("验证失败：DateTimeOriginal/CreateDate 没有统一为 %s", before.TargetLocal)
	}
	if normalizeXMPOffset(after.OffsetTimeOriginal) != before.TargetOffset || normalizeXMPOffset(after.OffsetTimeDigitized) != before.TargetOffset {
		return fmt.Errorf("验证失败：时区不是预期值 %s（实际 %s / %s）", before.TargetOffset, after.OffsetTimeOriginal, after.OffsetTimeDigitized)
	}
	for _, value := range []string{after.XMPDateCreated, after.XMPCreateDate} {
		date, err := parseExifDate(value)
		if err != nil || !date.Time.Equal(expected.Time) || normalizeXMPOffset(date.RawOffset) != before.TargetOffset {
			return fmt.Errorf("验证失败：XMP 拍摄或创建时间未同步")
		}
	}
	for _, value := range []string{after.IPTCDateCreated + " " + after.IPTCTimeCreated, after.IPTCDigitalDate + " " + after.IPTCDigitalTime} {
		date, err := parseExifDate(value)
		if err != nil || !date.Time.Equal(expected.Time.Truncate(time.Second)) || normalizeXMPOffset(date.RawOffset) != before.TargetOffset {
			return fmt.Errorf("验证失败：IPTC 拍摄或数字化时间未同步")
		}
	}
	if after.UserComment != appendAuditMarker(before.Meta.UserComment, marker) {
		return fmt.Errorf("验证失败：原备注或审计标记未完整保留")
	}
	if before.Meta.ModifyDate != after.ModifyDate || before.Meta.OffsetTime != after.OffsetTime {
		return fmt.Errorf("验证失败：不应修改的 ModifyDate/OffsetTime 发生变化")
	}
	if before.Meta.XMPModifyDate != after.XMPModifyDate || before.Meta.MetadataDate != after.MetadataDate || before.Meta.HistoryWhen != after.HistoryWhen {
		return fmt.Errorf("验证失败：不应修改的 XMP 修改/历史时间发生变化")
	}
	if before.Meta.GPSDateStamp != after.GPSDateStamp || before.Meta.GPSTimeStamp != after.GPSTimeStamp {
		return fmt.Errorf("验证失败：GPS 日期时间发生变化")
	}
	return nil
}

func copyFileExact(source, destination string) error {
	return copyFile(source, destination, os.O_EXCL)
}

func copyFile(source, destination string, mode int) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|mode, info.Mode())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Chtimes(destination, info.ModTime(), info.ModTime())
}

func fileSHA256(path string) ([32]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return [32]byte{}, err
	}
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	return result, nil
}

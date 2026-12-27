package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type metadata struct {
	FileType               string
	XMPDateTimeOriginal    string
	DateTimeOriginal       string
	CreateDate             string
	ModifyDate             string
	SubSecDateTimeOriginal string
	SubSecCreateDate       string
	SubSecModifyDate       string
	OffsetTime             string
	OffsetTimeOriginal     string
	OffsetTimeDigitized    string
	XMPDateCreated         string
	XMPCreateDate          string
	XMPModifyDate          string
	MetadataDate           string
	IPTCDateCreated        string
	IPTCTimeCreated        string
	IPTCDigitalDate        string
	IPTCDigitalTime        string
	HistoryWhen            string
	GPSDateStamp           string
	GPSTimeStamp           string
	GPSDateTime            string
	GPSLatitude            string
	GPSLongitude           string
	UserComment            string
	IPTCDigest             string
	CurrentIPTCDigest      string
	ImageDataHash          string
	CreatorTool            string
	RawFileName            string
	PreservedFileName      string
}

type analysisState int

const (
	stateConsistent analysisState = iota
	stateInitialResidue
	stateMarkerMaintenance
	stateAmbiguous
	stateUnreadable
	stateRepairFailed
)

func (s analysisState) Label() string {
	switch s {
	case stateConsistent:
		return "时间一致"
	case stateInitialResidue:
		return "待修复"
	case stateMarkerMaintenance:
		return "摘要维护"
	case stateAmbiguous:
		return "需人工检查"
	case stateUnreadable:
		return "读取失败"
	case stateRepairFailed:
		return "修复失败"
	default:
		return "未知"
	}
}

type analysisResult struct {
	File         string
	Meta         metadata
	State        analysisState
	Reason       string
	TargetLocal  string
	SourceOffset string
	TargetOffset string
	ShiftMinutes int
	GPSReference GPSTimezoneReference
}

func (r analysisResult) Repairable() bool {
	return r.State == stateInitialResidue || r.State == stateMarkerMaintenance
}

type parsedDate struct {
	Time      time.Time
	Local     string
	Fraction  string
	RawOffset string
}

var datePattern = regexp.MustCompile(`^(\d{4}:\d{2}:\d{2})[ T](\d{2}:\d{2}:\d{2})(\.\d+)?(Z|[+-]\d{2}:\d{2})?$`)
var offsetPattern = regexp.MustCompile(`^([+-])(\d{2}):(\d{2})$`)

func findExifTool() (string, error) {
	path, err := exec.LookPath("exiftool")
	if err != nil {
		return "", errors.New("PATH 中没有找到 exiftool；请先确认 ExifTool 可在命令行直接运行")
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		return abs, nil
	}
	return path, nil
}

func readMetadata(exifTool, file string) (metadata, error) {
	return readMetadataWithRunner(directExifToolRunner{exifTool: exifTool}, file)
}

func readMetadataWithRunner(runner exifToolCommandRunner, file string) (metadata, error) {
	all, failures := readMetadataBatchWithRunner([]string{file}, nil, runner)
	if err := failures[file]; err != nil {
		return metadata{}, err
	}
	value, ok := all[file]
	if !ok {
		return metadata{}, errors.New("ExifTool 没有返回该文件的记录")
	}
	return value, nil
}

// GUI and CLI use the same per-file error handling and classification.
func scanFiles(ctx context.Context, exifTool string, files []string, reading, analyzing func(int, int)) ([]analysisResult, error) {
	rows, failures, err := readMetadataBatchWithProgressContext(ctx, exifTool, files, reading)
	if err != nil {
		return nil, err
	}
	results := make([]analysisResult, len(files))
	analyzing(0, len(files))
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if failure := failures[file]; failure != nil {
			results[i] = analysisResult{File: file, State: stateUnreadable, Reason: failure.Error()}
		} else {
			results[i] = analyzePhotoMetadata(file, rows[file])
		}
		if (i+1)%100 == 0 || i+1 == len(files) {
			analyzing(i+1, len(files))
		}
	}
	return results, ctx.Err()
}

func readMetadataBatch(exifTool string, files []string) (map[string]metadata, map[string]error) {
	return readMetadataBatchWithProgress(exifTool, files, nil)
}

func readMetadataBatchWithProgress(exifTool string, files []string, progress func(done, total int)) (map[string]metadata, map[string]error) {
	results, failures, _ := readMetadataBatchWithProgressContext(context.Background(), exifTool, files, progress)
	return results, failures
}

func readMetadataBatchWithProgressContext(ctx context.Context, exifTool string, files []string, progress func(done, total int)) (map[string]metadata, map[string]error, error) {
	if err := ctx.Err(); err != nil {
		return make(map[string]metadata), make(map[string]error), err
	}
	if len(files) == 0 {
		return make(map[string]metadata), make(map[string]error), nil
	}
	// Each worker owns one ExifTool process. A shared session serializes requests.
	workers := min(4, (len(files)+15)/16)
	type update struct {
		done     int
		rows     map[string]metadata
		failures map[string]error
		err      error
	}
	updates := make(chan update, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group := files[len(files)*worker/workers : len(files)*(worker+1)/workers]
		wg.Go(func() {
			runner := exifToolCommandRunner(directExifToolRunner{exifTool: exifTool})
			session, err := newExifToolSession(exifTool)
			if err == nil {
				runner = session
				defer session.Close()
			}
			last := 0
			rows, failures, err := readMetadataBatchWithArguments(ctx, group, func(done, total int) {
				updates <- update{done: done - last}
				last = done
			}, runner, metadataReadArguments(false))
			updates <- update{rows: rows, failures: failures, err: err}
		})
	}
	go func() { wg.Wait(); close(updates) }()
	rows := make(map[string]metadata, len(files))
	failures := make(map[string]error)
	done := 0
	var readErr error
	for item := range updates {
		for file, row := range item.rows {
			rows[file] = row
		}
		for file, err := range item.failures {
			failures[file] = err
		}
		if item.err != nil {
			readErr = item.err
		}
		done += item.done
		if item.done > 0 && progress != nil {
			progress(done, len(files))
		}
	}
	if err := ctx.Err(); err != nil {
		readErr = err
	}
	return rows, failures, readErr
}

func readMetadataBatchWithRunner(files []string, progress func(done, total int), runner exifToolCommandRunner) (map[string]metadata, map[string]error) {
	results, failures, _ := readMetadataBatchWithRunnerContext(context.Background(), files, progress, runner)
	return results, failures
}

func readMetadataBatchWithRunnerContext(ctx context.Context, files []string, progress func(done, total int), runner exifToolCommandRunner) (map[string]metadata, map[string]error, error) {
	return readMetadataBatchWithArguments(ctx, files, progress, runner, metadataReadArguments(true))
}

func readMetadataBatchWithArguments(ctx context.Context, files []string, progress func(done, total int), runner exifToolCommandRunner, args []string) (map[string]metadata, map[string]error, error) {
	results := make(map[string]metadata, len(files))
	failures := make(map[string]error)
	byDirectory := make(map[string][]string)
	for _, file := range files {
		clean := filepath.Clean(file)
		dir := filepath.Dir(clean)
		byDirectory[dir] = append(byDirectory[dir], clean)
	}

	done := 0
	const batchSize = 16
	for dir, group := range byDirectory {
		for start := 0; start < len(group); start += batchSize {
			if err := ctx.Err(); err != nil {
				return results, failures, err
			}
			end := min(start+batchSize, len(group))
			batch := group[start:end]
			names := make([]string, 0, len(batch))
			for _, file := range batch {
				names = append(names, filepath.Base(file))
			}
			stdout, stderr, runErr := runner.RunFiles(dir, names, args...)
			if cancelErr := ctx.Err(); cancelErr != nil {
				return results, failures, cancelErr
			}
			// ExifTool can return usable records AND a nonzero status in the
			// same batch. Report that status only for files without a record.
			var rows []map[string]any
			parseErr := json.Unmarshal(stdout, &rows)
			if parseErr == nil {
				for _, row := range rows {
					file := filepath.Join(dir, filepath.Base(getString(row, "SourceFile")))
					kind := getString(row, "File:FileType")
					if problem := getString(row, "ExifTool:Error"); problem != "" {
						failures[file] = errors.New(problem)
					} else if (isXMP(file) && kind != "XMP") || (!isXMP(file) && kind != "JPEG") {
						failures[file] = fmt.Errorf("文件内容与扩展名不符，检测到的格式为 %s", firstNonEmpty(kind, "未知"))
					} else {
						results[file] = decodeMetadata(row)
					}
				}
			}
			for _, file := range batch {
				if _, ok := results[file]; ok || failures[file] != nil {
					continue
				}
				switch {
				case runErr != nil:
					failures[file] = fmt.Errorf("ExifTool 读取失败：%w %s", runErr, strings.TrimSpace(stderr))
				case parseErr != nil:
					failures[file] = fmt.Errorf("无法解析 ExifTool JSON：%w", parseErr)
				default:
					failures[file] = errors.New("ExifTool 没有返回该文件的记录")
				}
			}
			done += len(batch)
			if progress != nil {
				progress(done, len(files))
			}
		}
	}
	return results, failures, nil
}

func metadataReadArguments(includeImageHash bool) []string {
	args := []string{
		"-j", "-G1", "-s", "-n", "-a",
		"-api", "RequestAll=3",
		"-Error", "-File:FileType",
		"-XMP-exif:DateTimeOriginal",
		"-ExifIFD:DateTimeOriginal",
		"-ExifIFD:CreateDate",
		"-IFD0:ModifyDate",
		"-ExifIFD:SubSecTimeOriginal",
		"-ExifIFD:SubSecTimeDigitized",
		"-ExifIFD:SubSecTime",
		"-Composite:SubSecDateTimeOriginal",
		"-Composite:SubSecCreateDate",
		"-Composite:SubSecModifyDate",
		"-ExifIFD:OffsetTime",
		"-ExifIFD:OffsetTimeOriginal",
		"-ExifIFD:OffsetTimeDigitized",
		"-XMP-photoshop:DateCreated",
		"-XMP-xmp:CreateDate",
		"-XMP-xmp:ModifyDate",
		"-XMP-xmp:MetadataDate",
		"-IPTC:DateCreated",
		"-IPTC:TimeCreated",
		"-IPTC:DigitalCreationDate",
		"-IPTC:DigitalCreationTime",
		"-XMP-xmpMM:HistoryWhen",
		"-GPS:GPSDateStamp",
		"-GPS:GPSTimeStamp",
		"-Composite:GPSDateTime",
		"-Composite:GPSLatitude",
		"-Composite:GPSLongitude",
		"-XMP-exif:GPSLatitude",
		"-XMP-exif:GPSLongitude",
		"-XMP-exif:GPSDateTime",
		"-ExifIFD:UserComment",
		"-Photoshop:IPTCDigest",
		"-File:CurrentIPTCDigest",
		"-XMP-xmp:CreatorTool",
		"-XMP-crs:RawFileName",
		"-XMP-xmpMM:PreservedFileName",
	}
	if includeImageHash {
		args = append(args, "-File:ImageDataHash")
	}
	return args
}

func runExifToolForFiles(exifTool, dir string, names []string, args ...string) ([]byte, string, error) {
	argFile, err := os.CreateTemp("", "lrtimezonefix-*.args")
	if err != nil {
		return nil, "", fmt.Errorf("无法创建 ExifTool UTF-8 参数文件：%w", err)
	}
	argPath := argFile.Name()
	defer os.Remove(argPath)

	var content strings.Builder
	content.WriteString("--\n")
	for _, name := range names {
		// ExifTool argfiles use one argument per line. Newlines are not valid in
		// Windows filenames. Prefix names so '#' cannot start a comment.
		content.WriteString("." + string(filepath.Separator) + name)
		content.WriteByte('\n')
	}
	if _, err := argFile.WriteString(content.String()); err != nil {
		argFile.Close()
		return nil, "", fmt.Errorf("无法写入 ExifTool UTF-8 参数文件：%w", err)
	}
	if err := argFile.Close(); err != nil {
		return nil, "", err
	}

	args = append(args, "-charset", "filename=UTF8", "-@", argPath)
	return runExifTool(exifTool, dir, args...)
}

func decodeMetadata(m map[string]any) metadata {
	mainOriginal := getString(m, "ExifIFD:DateTimeOriginal")
	mainCreate := getString(m, "ExifIFD:CreateDate")
	mainModify := getString(m, "IFD0:ModifyDate")
	result := metadata{
		FileType:               getString(m, "File:FileType"),
		XMPDateTimeOriginal:    getString(m, "XMP-exif:DateTimeOriginal"),
		DateTimeOriginal:       mainOriginal,
		CreateDate:             mainCreate,
		ModifyDate:             mainModify,
		SubSecDateTimeOriginal: firstNonEmpty(getString(m, "Composite:SubSecDateTimeOriginal"), combineSubSec(mainOriginal, getString(m, "ExifIFD:SubSecTimeOriginal"), getString(m, "ExifIFD:OffsetTimeOriginal"))),
		SubSecCreateDate:       firstNonEmpty(getString(m, "Composite:SubSecCreateDate"), combineSubSec(mainCreate, getString(m, "ExifIFD:SubSecTimeDigitized"), getString(m, "ExifIFD:OffsetTimeDigitized"))),
		SubSecModifyDate:       firstNonEmpty(getString(m, "Composite:SubSecModifyDate"), combineSubSec(mainModify, getString(m, "ExifIFD:SubSecTime"), getString(m, "ExifIFD:OffsetTime"))),
		OffsetTime:             getString(m, "ExifIFD:OffsetTime"),
		OffsetTimeOriginal:     getString(m, "ExifIFD:OffsetTimeOriginal"),
		OffsetTimeDigitized:    getString(m, "ExifIFD:OffsetTimeDigitized"),
		XMPDateCreated:         getString(m, "XMP-photoshop:DateCreated"),
		XMPCreateDate:          getString(m, "XMP-xmp:CreateDate"),
		XMPModifyDate:          getString(m, "XMP-xmp:ModifyDate"),
		MetadataDate:           getString(m, "XMP-xmp:MetadataDate"),
		IPTCDateCreated:        getString(m, "IPTC:DateCreated"),
		IPTCTimeCreated:        getString(m, "IPTC:TimeCreated"),
		IPTCDigitalDate:        getString(m, "IPTC:DigitalCreationDate"),
		IPTCDigitalTime:        getString(m, "IPTC:DigitalCreationTime"),
		HistoryWhen:            getString(m, "XMP-xmpMM:HistoryWhen"),
		GPSDateStamp:           getString(m, "GPS:GPSDateStamp"),
		GPSTimeStamp:           getString(m, "GPS:GPSTimeStamp"),
		GPSDateTime:            getString(m, "Composite:GPSDateTime"),
		GPSLatitude:            getString(m, "Composite:GPSLatitude"),
		GPSLongitude:           getString(m, "Composite:GPSLongitude"),
		UserComment:            getString(m, "ExifIFD:UserComment"),
		IPTCDigest:             getString(m, "Photoshop:IPTCDigest"),
		CurrentIPTCDigest:      getString(m, "File:CurrentIPTCDigest"),
		ImageDataHash:          getString(m, "File:ImageDataHash"),
		CreatorTool:            getString(m, "XMP-xmp:CreatorTool"),
		RawFileName:            getString(m, "XMP-crs:RawFileName"),
		PreservedFileName:      getString(m, "XMP-xmpMM:PreservedFileName"),
	}
	if result.FileType == "XMP" {
		result.GPSLatitude = getString(m, "XMP-exif:GPSLatitude")
		result.GPSLongitude = getString(m, "XMP-exif:GPSLongitude")
		result.GPSDateTime = getString(m, "XMP-exif:GPSDateTime")
		result.SubSecDateTimeOriginal = result.XMPDateTimeOriginal
		result.SubSecCreateDate = result.XMPCreateDate
		if date, err := parseExifDate(result.XMPDateTimeOriginal); err == nil {
			result.DateTimeOriginal = date.Time.Format("2006:01:02 15:04:05")
			result.OffsetTimeOriginal = normalizeXMPOffset(date.RawOffset)
		}
		if date, err := parseExifDate(result.XMPCreateDate); err == nil {
			result.CreateDate = date.Time.Format("2006:01:02 15:04:05")
			result.OffsetTimeDigitized = normalizeXMPOffset(date.RawOffset)
		}
	}
	return result
}

func runExifTool(exifTool, dir string, args ...string) ([]byte, string, error) {
	cmd := exec.Command(exifTool, args...)
	cmd.Dir = dir
	cmd.Env = cleanLocaleEnvironment(os.Environ())
	configureChildProcess(cmd)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.String(), err
}

func cleanLocaleEnvironment(env []string) []string {
	clean := make([]string, 0, len(env))
	for _, item := range env {
		upper := strings.ToUpper(item)
		if strings.HasPrefix(upper, "LC_ALL=") || strings.HasPrefix(upper, "LC_CTYPE=") || strings.HasPrefix(upper, "LANG=") {
			continue
		}
		clean = append(clean, item)
	}
	return clean
}

func getString(m map[string]any, key string) string {
	value, ok := m[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, v := range typed {
			parts = append(parts, fmt.Sprint(v))
		}
		return strings.Join(parts, ", ")
	default:
		return fmt.Sprint(typed)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func combineSubSec(main, subSec, offset string) string {
	if main == "" {
		return ""
	}
	if subSec != "" {
		main += "." + strings.TrimPrefix(subSec, ".")
	}
	return main + offset
}

func parseExifDate(value string) (parsedDate, error) {
	parts := datePattern.FindStringSubmatch(strings.TrimSpace(value))
	if parts == nil {
		return parsedDate{}, fmt.Errorf("无法解析日期 %q", value)
	}
	// Keep the original fraction for writes. Parse the wall clock without its
	// offset so differences remain local, including across a date boundary.
	local := parts[1] + " " + parts[2] + parts[3]
	t, err := time.Parse("2006:01:02 15:04:05", local)
	if err != nil || t.Year() == 0 {
		return parsedDate{}, fmt.Errorf("无效日期 %q", value)
	}
	if parts[4] != "" {
		if _, err := parseOffset(parts[4]); err != nil {
			return parsedDate{}, err
		}
	}
	return parsedDate{Time: t, Local: local, Fraction: parts[3], RawOffset: parts[4]}, nil
}

const maxOffsetMinutes = 14 * 60

func parseOffset(value string) (int, error) {
	if strings.TrimSpace(value) == "Z" {
		return 0, nil
	}
	match := offsetPattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, fmt.Errorf("无法解析时区 %q", value)
	}
	hours, _ := strconv.Atoi(match[2])
	minutes, _ := strconv.Atoi(match[3])
	total := hours*60 + minutes
	if total > maxOffsetMinutes || minutes > 59 {
		return 0, fmt.Errorf("无效时区 %q", value)
	}
	if match[1] == "-" {
		total = -total
	}
	return total, nil
}

func formatOffset(minutes int) string {
	sign := "+"
	if minutes < 0 {
		sign = "-"
		minutes = -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

func hasLightroomOrRAWSource(m metadata) bool {
	if strings.Contains(strings.ToLower(m.CreatorTool), "lightroom") {
		return true
	}
	for _, name := range []string{m.RawFileName, m.PreservedFileName} {
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".nef" || ext == ".cr2" || ext == ".cr3" || ext == ".arw" || ext == ".raf" || ext == ".dng" {
			return true
		}
	}
	return false
}

func analyzeMetadata(file string, m metadata) analysisResult {
	return analyzeMetadataWithTargetOffset(file, m, "")
}

func analyzeMetadataWithTargetOffset(file string, m metadata, targetOffset string) analysisResult {
	base := analysisResult{File: file, Meta: m}
	if isXMP(file) {
		original, originalErr := parseExifDate(m.XMPDateTimeOriginal)
		created, createdErr := parseExifDate(m.XMPDateCreated)
		if originalErr != nil || createdErr != nil || !original.Time.Truncate(time.Second).Equal(created.Time.Truncate(time.Second)) || (targetOffset == "" && normalizeXMPOffset(original.RawOffset) != normalizeXMPOffset(created.RawOffset)) {
			base.State = stateAmbiguous
			base.Reason = "XMP 拍摄时间与 Photoshop DateCreated 缺失或不一致，需人工检查"
			return base
		}
	}
	// Use the EXIF main timestamps (whole seconds) for timezone inference. Some
	// Lightroom exports represent the same subsecond as .809 in one field and
	// .81 in another, which is a harmless 1 ms formatting/rounding difference.
	// Preserve the more precise DateTimeOriginal value only for the write target.
	if m.DateTimeOriginal == "" || m.CreateDate == "" {
		base.State = stateAmbiguous
		base.Reason = "缺少有效的拍摄时间或创建时间，无法计算时差"
		return base
	}
	dtoClock, err := parseExifDate(m.DateTimeOriginal)
	if err != nil {
		base.State = stateAmbiguous
		base.Reason = err.Error()
		return base
	}
	createClock, err := parseExifDate(m.CreateDate)
	if err != nil {
		base.State = stateAmbiguous
		base.Reason = err.Error()
		return base
	}
	dtoPrecise, err := parseExifDate(firstNonEmpty(m.SubSecDateTimeOriginal, m.DateTimeOriginal))
	if err != nil {
		base.State = stateAmbiguous
		base.Reason = err.Error()
		return base
	}
	if targetOffset != "" {
		for _, offset := range []string{targetOffset, m.OffsetTimeOriginal, m.OffsetTimeDigitized} {
			if offset == "" {
				continue
			}
			if _, err := parseOffset(offset); err != nil {
				base.State, base.Reason = stateAmbiguous, err.Error()
				return base
			}
		}
		wallDelta := dtoClock.Time.Sub(createClock.Time)
		if wallDelta%time.Minute != 0 || wallDelta > 14*time.Hour || wallDelta < -14*time.Hour {
			base.State = stateAmbiguous
			base.Reason = "拍摄与创建时间差不是合理的整分钟时区调整，需人工检查"
			return base
		}
		matches := wallDelta == 0 && normalizeXMPOffset(m.OffsetTimeOriginal) == targetOffset && normalizeXMPOffset(m.OffsetTimeDigitized) == targetOffset
		if isXMP(file) {
			created, _ := parseExifDate(m.XMPDateCreated)
			matches = matches && normalizeXMPOffset(created.RawOffset) == targetOffset
		}
		if matches {
			// Retain the existing digest maintenance behavior for an otherwise
			// consistent JPEG.
			return analyzeMetadata(file, m)
		}
		if !hasLightroomOrRAWSource(m) {
			base.State = stateAmbiguous
			base.Reason = "没有找到 Lightroom/RAW 来源证据，拒绝自动修改"
			return base
		}
		base.State = stateInitialResidue
		base.Reason = "优先采用 GPS 坐标对应的拍摄地时区，保留拍摄钟面时间并同步创建时间与偏移"
		base.TargetLocal = dtoPrecise.Local
		base.SourceOffset = normalizeXMPOffset(m.OffsetTimeOriginal)
		base.TargetOffset = targetOffset
		base.ShiftMinutes = int(wallDelta / time.Minute)
		return base
	}
	originalOffset, originalOffsetErr := parseOffset(m.OffsetTimeOriginal)
	createOffset, err := parseOffset(m.OffsetTimeDigitized)
	if err != nil {
		base.State = stateAmbiguous
		base.Reason = "创建时间缺少有效的时区偏移，无法确定原 UTC 时刻"
		return base
	}

	wallDelta := dtoClock.Time.Sub(createClock.Time)
	if wallDelta%time.Minute != 0 {
		base.State = stateAmbiguous
		base.Reason = "两组时间的差值不是整分钟，拒绝自动推断"
		return base
	}
	deltaMinutes := int(wallDelta / time.Minute)
	// Lightroom can drop the original UTC suffix after shifting capture time,
	// while retaining an explicit UTC offset on CreateDate. Only accept this
	// specific missing-offset case; an absent offset alone does not imply UTC.
	missingUTCOriginal := strings.TrimSpace(m.OffsetTimeOriginal) == "" && createOffset == 0 && deltaMinutes != 0
	if originalOffsetErr != nil && !missingUTCOriginal {
		base.State = stateAmbiguous
		base.Reason = "拍摄时间缺少有效的时区偏移，现有信息不足以推断"
		return base
	}
	digestMismatch := m.IPTCDigest != "" && m.CurrentIPTCDigest != "" && !strings.EqualFold(m.IPTCDigest, m.CurrentIPTCDigest)
	hasMarker := strings.Contains(m.UserComment, auditPrefix)

	if deltaMinutes == 0 && originalOffset == createOffset {
		if hasMarker && digestMismatch {
			base.State = stateMarkerMaintenance
			base.Reason = "时间已一致，但本工具标记存在且 IPTCDigest 需要刷新"
			base.TargetLocal = dtoPrecise.Local
			base.SourceOffset = formatOffset(originalOffset)
			base.TargetOffset = formatOffset(originalOffset)
			return base
		}
		base.State = stateConsistent
		if digestMismatch {
			base.Reason = "时间一致，但检测到非本工具产生的 IPTCDigest 不一致；未自动修改"
		}
		return base
	}

	if !hasLightroomOrRAWSource(m) {
		base.State = stateAmbiguous
		base.Reason = "没有找到 Lightroom/RAW 来源证据，拒绝自动修改"
		return base
	}

	if originalOffset == createOffset && deltaMinutes != 0 {
		targetOffset := createOffset + deltaMinutes
		if abs(deltaMinutes) > maxOffsetMinutes || abs(targetOffset) > maxOffsetMinutes {
			base.State = stateAmbiguous
			base.Reason = "推断出的时区超出合理范围"
			return base
		}
		base.State = stateInitialResidue
		base.Reason = "拍摄时间已平移，但 OffsetTimeOriginal 仍与旧数字化时区相同"
		if isXMP(file) {
			base.Reason = "XMP 拍摄时间已平移，但三个时间字段仍残留相同旧时区；可独立修正，无需 RAW"
		}
		if missingUTCOriginal {
			base.Reason = "拍摄时间已平移且拍摄时区缺失，原创建时间明确为 UTC+0；按两组时间差推断目标偏移"
		}
		base.TargetLocal = dtoPrecise.Local
		base.SourceOffset = formatOffset(createOffset)
		base.TargetOffset = formatOffset(targetOffset)
		base.ShiftMinutes = deltaMinutes
		return base
	}

	base.State = stateAmbiguous
	base.Reason = "字段之间的差异无法唯一解释为未经处理的 Lightroom 时区调整"
	return base
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

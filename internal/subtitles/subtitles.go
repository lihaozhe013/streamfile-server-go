package subtitles

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const MaxSubtitleBytes = 5 * 1024 * 1024

type Encoding string

const (
	EncodingAuto    Encoding = "auto"
	EncodingUTF8    Encoding = "utf-8"
	EncodingGB18030 Encoding = "gb18030"
)

var (
	timingPattern  = regexp.MustCompile(`^(\d+):([0-5]\d):([0-5]\d),(\d{3})[\t\n\f\r \p{Zs}]+-->[\t\n\f\r \p{Zs}]+(\d+):([0-5]\d):([0-5]\d),(\d{3})(?:[\t\n\f\r \p{Zs}]+.*)?$`)
	blockSplitter  = regexp.MustCompile(`\n{2,}`)
	cueNumber      = regexp.MustCompile(`^\d+$`)
	assOverrideTag = regexp.MustCompile(`\{\\[^}]*\}`)
	fontTag        = regexp.MustCompile(`(?i)</?font(?:[\t\n\f\r \p{Zs}]+[^>]*)?>`)
	allowedTag     = regexp.MustCompile(`(?i)&lt;(/?)(i|b|u)&gt;`)
)

// ConvertSRTToVTT decodes an SRT byte stream and converts every cue to safe
// WebVTT. It returns nil for undecodable input, malformed cues, or empty files.
func ConvertSRTToVTT(data []byte, encoding Encoding) *string {
	source, ok := decodeSubtitle(data, encoding)
	if !ok {
		return nil
	}

	source = strings.TrimPrefix(source, "\uFEFF")
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\r", "\n")
	source = jsTrim(source)
	if source == "" {
		return nil
	}

	blocks := blockSplitter.Split(source, -1)
	cues := make([]string, 0, len(blocks))
	var previousStart int64 = -1

	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		timingIndex := 0
		if len(lines) > 0 && cueNumber.MatchString(jsTrim(lines[0])) {
			timingIndex = 1
		}
		if timingIndex >= len(lines) {
			return nil
		}
		match := timingPattern.FindStringSubmatch(jsTrim(lines[timingIndex]))
		text := jsTrim(strings.Join(lines[timingIndex+1:], "\n"))
		if match == nil || text == "" {
			return nil
		}

		start, okStart := timestampMilliseconds(match, 1)
		end, okEnd := timestampMilliseconds(match, 5)
		if !okStart || !okEnd || start < previousStart || end <= start {
			return nil
		}
		previousStart = start

		cues = append(cues, webVTTTimestamp(match, 1)+" --> "+webVTTTimestamp(match, 5)+"\n"+safeCueText(text))
	}
	if len(cues) == 0 {
		return nil
	}
	result := "WEBVTT\n\n" + strings.Join(cues, "\n\n") + "\n"
	return &result
}

func decodeSubtitle(data []byte, encoding Encoding) (string, bool) {
	var candidates []Encoding
	if encoding == EncodingAuto {
		candidates = []Encoding{EncodingUTF8, EncodingGB18030}
	} else {
		candidates = []Encoding{encoding}
	}
	for _, candidate := range candidates {
		switch candidate {
		case EncodingUTF8:
			if utf8.Valid(data) {
				return string(data), true
			}
		case EncodingGB18030:
			decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
			if err == nil && utf8.Valid(decoded) && !strings.ContainsRune(string(decoded), utf8.RuneError) {
				return string(decoded), true
			}
		}
	}
	return "", false
}

func jsTrim(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return r == '\uFEFF' || unicode.IsSpace(r)
	})
}

func timestampMilliseconds(match []string, offset int) (int64, bool) {
	hours, err1 := strconv.ParseInt(match[offset], 10, 64)
	minutes, err2 := strconv.ParseInt(match[offset+1], 10, 64)
	seconds, err3 := strconv.ParseInt(match[offset+2], 10, 64)
	millis, err4 := strconv.ParseInt(match[offset+3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return 0, false
	}
	return hours*3600000 + minutes*60000 + seconds*1000 + millis, true
}

func webVTTTimestamp(match []string, offset int) string {
	hours := match[offset]
	if len(hours) < 2 {
		hours = "0" + hours
	}
	return hours + ":" + match[offset+1] + ":" + match[offset+2] + "." + match[offset+3]
}

func safeCueText(text string) string {
	text = assOverrideTag.ReplaceAllString(text, "")
	text = fontTag.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "&", "&amp;")
	text = strings.ReplaceAll(text, "<", "&lt;")
	text = strings.ReplaceAll(text, ">", "&gt;")
	text = allowedTag.ReplaceAllString(text, "<$1$2>")
	return text
}

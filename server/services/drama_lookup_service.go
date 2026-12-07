package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const dramaLookupPermission = "dashboard.com_api_commit.visible"
const dramaLookupIndexFile = "byteplus_drama_lookup.json"

var (
	dramaLookupNumberPattern = regexp.MustCompile(`^[0-9]{1,24}$`)
	dramaLookupLongIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{24}$`)
	localDramaLookup         dramaLookupCache
)

type dramaLookupRecord struct {
	Number       string   `json:"number"`
	ID           string   `json:"id"`
	CNTitle      string   `json:"cn_title"`
	Title        string   `json:"title"`
	Language     string   `json:"lang"`
	OnlineStatus string   `json:"online_status"`
	UnlockType   string   `json:"unlock_type"`
	Groups       []string `json:"groups"`
}

type dramaLookupSnapshot struct {
	Source  string              `json:"source"`
	Records []dramaLookupRecord `json:"records"`
}

type dramaLookupIndex struct {
	source   string
	byNumber map[string][]*dramaLookupRecord
	byLongID map[string][]*dramaLookupRecord
}

func buildDramaLookupIndex(snapshot dramaLookupSnapshot) (*dramaLookupIndex, error) {
	if strings.TrimSpace(snapshot.Source) == "" || len(snapshot.Records) == 0 {
		return nil, fmt.Errorf("missing workbook metadata or records")
	}
	index := &dramaLookupIndex{
		source: filepath.Base(snapshot.Source), byNumber: make(map[string][]*dramaLookupRecord),
		byLongID: make(map[string][]*dramaLookupRecord),
	}
	for offset := range snapshot.Records {
		record := &snapshot.Records[offset]
		if !dramaLookupLongIDPattern.MatchString(record.ID) || len(record.Groups) == 0 ||
			(record.Number != "" && !dramaLookupNumberPattern.MatchString(record.Number)) {
			return nil, fmt.Errorf("invalid workbook record at position %d", offset+1)
		}
		longID := strings.ToLower(record.ID)
		index.byLongID[longID] = append(index.byLongID[longID], record)
		if record.Number != "" {
			index.byNumber[record.Number] = append(index.byNumber[record.Number], record)
		}
	}
	return index, nil
}

func (index *dramaLookupIndex) find(query string) []*dramaLookupRecord {
	if dramaLookupLongIDPattern.MatchString(query) {
		if matches := index.byLongID[strings.ToLower(query)]; len(matches) > 0 {
			return matches
		}
	}
	if matches := index.byNumber[query]; len(matches) > 0 {
		return matches
	}
	return []*dramaLookupRecord{}
}

type dramaLookupCache struct {
	mu    sync.Mutex
	info  os.FileInfo
	index *dramaLookupIndex
}

func (cache *dramaLookupCache) load(path string) (*dramaLookupIndex, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 24<<20 {
		return nil, fmt.Errorf("invalid lookup index file")
	}
	if cache.index != nil && os.SameFile(cache.info, info) &&
		cache.info.ModTime().Equal(info.ModTime()) && cache.info.Size() == info.Size() {
		return cache.index, nil
	}
	var snapshot dramaLookupSnapshot
	if err := json.NewDecoder(file).Decode(&snapshot); err != nil {
		return nil, err
	}
	index, err := buildDramaLookupIndex(snapshot)
	if err != nil {
		return nil, err
	}
	cache.info, cache.index = info, index
	return index, nil
}

func DramaLookupHandler(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, err := currentUserFromSessionCookie(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录后查询"})
		return
	}
	record, err := getPermissionRecordByUserID(user.ID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "暂时无法核对查询权限，请稍后重试"})
		return
	}
	permissions := DefaultDashboardPermissions(user.Username)
	if record != nil {
		permissions = record.Permissions
	}
	if !permissions[dramaLookupPermission] {
		c.JSON(http.StatusForbidden, gin.H{"error": "没有剧集查询权限"})
		return
	}
	query := strings.TrimSpace(c.Query("id"))
	if !dramaLookupNumberPattern.MatchString(query) && !dramaLookupLongIDPattern.MatchString(query) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入数字剧集编号或 24 位剧集 ID"})
		return
	}
	path := filepath.Join(projectRootDir(), "server", "data", dramaLookupIndexFile)
	index, err := localDramaLookup.load(path)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "本地 BytePlus 清单尚未导入或无法读取"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": index.source, "matches": index.find(query)})
}

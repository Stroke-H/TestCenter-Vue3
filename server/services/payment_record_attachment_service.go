package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type PaymentAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

func ensurePaymentAttachmentTable(ctx context.Context) error {
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS payment_record_attachments (
 id VARCHAR(64) PRIMARY KEY, owner_id VARCHAR(128) NOT NULL, name VARCHAR(255) NOT NULL,
 mime VARCHAR(64) NOT NULL, content MEDIUMBLOB NOT NULL, created_at DATETIME NOT NULL,
 file_token VARCHAR(255) NOT NULL DEFAULT '', app_token VARCHAR(255) NOT NULL DEFAULT ''
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	return err
}

func UploadPaymentAttachmentHandler(c *gin.Context) {
	user, err := CurrentUserFromRequest(c)
	if err != nil {
		c.JSON(401, gin.H{"error": "请先登录"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6<<20)
	if err = c.Request.ParseMultipartForm(6 << 20); err != nil {
		c.JSON(400, gin.H{"error": "图片不能超过5MB"})
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(400, gin.H{"error": "请选择图片"})
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (5<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 5<<20 {
		c.JSON(400, gin.H{"error": "图片为空或超过5MB"})
		return
	}
	mime := http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/gif" && mime != "image/webp" {
		c.JSON(400, gin.H{"error": "仅支持PNG、JPEG、GIF、WebP图片"})
		return
	}
	if len([]rune(header.Filename)) > 255 {
		c.JSON(400, gin.H{"error": "文件名过长"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err = ensurePaymentAttachmentTable(ctx); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	id := uuid.NewString()
	_, err = db.ExecContext(ctx, `INSERT INTO payment_record_attachments(id,owner_id,name,mime,content,created_at) VALUES(?,?,?,?,?,?)`, id, user.ID, header.Filename, mime, data, time.Now())
	if err != nil {
		c.JSON(500, gin.H{"error": "图片保存失败"})
		return
	}
	c.JSON(201, PaymentAttachment{ID: id, Name: header.Filename, URL: "/api/payment-records/attachments/" + id})
}

func DownloadPaymentAttachmentHandler(c *gin.Context) {
	user, err := CurrentUserFromRequest(c)
	if err != nil {
		c.Status(401)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err = ensurePaymentRecordsTable(ctx); err != nil {
		c.Status(500)
		return
	}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		c.Status(500)
		return
	}
	var data []byte
	var mime string
	err = db.QueryRowContext(ctx, `SELECT content,mime FROM payment_record_attachments a WHERE a.id=? AND
 (a.owner_id=? OR EXISTS(SELECT 1 FROM payment_records r WHERE JSON_CONTAINS(COALESCE(r.attachments_json,'[]'),JSON_OBJECT('id',a.id))))`, c.Param("attachment_id"), user.ID).Scan(&data, &mime)
	if err != nil {
		c.Status(404)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, mime, data)
}

func loadPaymentAttachments(ctx context.Context, id string) ([]PaymentAttachment, error) {
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return nil, err
	}
	var raw string
	if err = db.QueryRowContext(ctx, `SELECT COALESCE(attachments_json,'[]') FROM payment_records WHERE id=?`, id).Scan(&raw); err != nil {
		return nil, err
	}
	items := []PaymentAttachment{}
	err = json.Unmarshal([]byte(raw), &items)
	return items, err
}

func validatePaymentAttachments(ctx context.Context, items []PaymentAttachment, userID, recordID string) ([]PaymentAttachment, error) {
	if len(items) > 5 {
		return nil, fmt.Errorf("最多添加5张图片")
	}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return nil, err
	}
	result := []PaymentAttachment{}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		var name string
		err = db.QueryRowContext(ctx, `SELECT name FROM payment_record_attachments a WHERE a.id=? AND
  (a.owner_id=? OR EXISTS(SELECT 1 FROM payment_records r WHERE r.id=? AND JSON_CONTAINS(COALESCE(r.attachments_json,'[]'),JSON_OBJECT('id',a.id))))`, item.ID, userID, recordID).Scan(&name)
		if err != nil {
			return nil, fmt.Errorf("附件不存在或无权使用，请重新上传")
		}
		result = append(result, PaymentAttachment{ID: item.ID, Name: name, URL: "/api/payment-records/attachments/" + item.ID})
	}
	return result, nil
}

func paymentAttachmentFeishuTokens(ctx context.Context, recordID, tenantToken, appToken string) ([]map[string]string, error) {
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return nil, err
	}
	var raw sql.NullString
	if err = db.QueryRowContext(ctx, `SELECT attachments_json FROM payment_records WHERE id=?`, recordID).Scan(&raw); err != nil {
		return nil, err
	}
	// Legacy rows may have attachments managed directly in Feishu. Leave them alone.
	if !raw.Valid {
		return nil, nil
	}
	items := []PaymentAttachment{}
	if err = json.Unmarshal([]byte(raw.String), &items); err != nil {
		return nil, err
	}
	tokens := []map[string]string{}
	for _, item := range items {
		var token, app, name string
		var content []byte
		if err = db.QueryRowContext(ctx, `SELECT file_token,app_token,name,content FROM payment_record_attachments WHERE id=?`, item.ID).Scan(&token, &app, &name, &content); err != nil {
			return nil, err
		}
		if token == "" || app != appToken {
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			for k, v := range map[string]string{"file_name": name, "parent_type": "bitable_file", "parent_node": appToken, "size": strconv.Itoa(len(content))} {
				if err = writer.WriteField(k, v); err != nil {
					return nil, err
				}
			}
			part, e := writer.CreateFormFile("file", name)
			if e != nil {
				return nil, e
			}
			if _, err = part.Write(content); err != nil {
				return nil, err
			}
			if err = writer.Close(); err != nil {
				return nil, err
			}
			req, e := http.NewRequestWithContext(ctx, "POST", "https://open.feishu.cn/open-apis/drive/v1/medias/upload_all", &buf)
			if e != nil {
				return nil, e
			}
			req.Header.Set("Authorization", "Bearer "+tenantToken)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			resp, e := (&http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
			if e != nil {
				return nil, fmt.Errorf("飞书附件上传失败")
			}
			var payload struct {
				Code int    `json:"code"`
				Msg  string `json:"msg"`
				Data struct {
					FileToken string `json:"file_token"`
				} `json:"data"`
			}
			e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload)
			resp.Body.Close()
			if e != nil || resp.StatusCode != 200 || payload.Code != 0 || payload.Data.FileToken == "" {
				return nil, fmt.Errorf("飞书附件上传失败（HTTP %d，code=%d）：%s", resp.StatusCode, payload.Code, payload.Msg)
			}
			token = payload.Data.FileToken
			if _, err = db.ExecContext(ctx, `UPDATE payment_record_attachments SET file_token=?,app_token=? WHERE id=?`, token, appToken, item.ID); err != nil {
				return nil, err
			}
		}
		tokens = append(tokens, map[string]string{"file_token": token})
	}
	return tokens, nil
}

package services

import "testing"

func TestPaymentRecordScreenshotsUseCorrectField(t *testing.T) {
	for _, test := range []struct {
		name        string
		attachments []map[string]string
		wantField   bool
	}{
		{name: "legacy attachments remain untouched", attachments: nil, wantField: false},
		{name: "remove platform-managed screenshots", attachments: []map[string]string{}, wantField: true},
		{name: "sync uploaded screenshots", attachments: []map[string]string{{"file_token": "example-token"}}, wantField: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields := map[string]interface{}{}
			paymentRecordFeishuSetScreenshots(fields, test.attachments)
			value, ok := fields["支付截图"]
			if ok != test.wantField {
				t.Fatalf("支付截图 present = %v, want %v", ok, test.wantField)
			}
			if _, ok := fields["附件"]; ok {
				t.Fatal("sync must not write the 附件 field")
			}
			if ok && len(value.([]map[string]string)) != len(test.attachments) {
				t.Fatal("attachment list was not preserved")
			}
		})
	}
}

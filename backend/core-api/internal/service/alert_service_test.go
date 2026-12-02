package service

import (
	"reflect"
	"testing"
)

func TestParsePhoneList(t *testing.T) {
	got := parsePhoneList(" +2348000000001, ,+2348000000002 ,")
	want := []string{"+2348000000001", "+2348000000002"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsePhoneList() = %v, want %v", got, want)
	}
	if got := parsePhoneList(""); len(got) != 0 {
		t.Fatalf("parsePhoneList(\"\") = %v, want empty", got)
	}
}

func TestCriticalAlertSMSRecipientsNeverIncludesReporter(t *testing.T) {
	reporter := "+2348000000100"
	responders := []string{"+2348000000001", reporter, "+2348000000002"}

	got := criticalAlertSMSRecipients(responders, reporter)
	want := []string{"+2348000000001", "+2348000000002"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("criticalAlertSMSRecipients() = %v, want %v", got, want)
	}

	if got := criticalAlertSMSRecipients(nil, reporter); len(got) != 0 {
		t.Fatalf("with no responders configured, got %v, want empty", got)
	}
}

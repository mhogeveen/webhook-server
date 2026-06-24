package main

import "testing"

func TestFormatTodo(t *testing.T) {
	tests := []struct {
		name    string
		payload WebhookTodoPostPayload
		want    string
	}{
		{
			name:    "description only",
			payload: WebhookTodoPostPayload{Description: "Buy milk"},
			want:    "Buy milk",
		},
		{
			name: "priority is wrapped in parentheses",
			payload: WebhookTodoPostPayload{
				Priority:    "A",
				Description: "Buy milk",
			},
			want: "(A) Buy milk",
		},
		{
			name: "creation date is included when set",
			payload: WebhookTodoPostPayload{
				CreationDate: "2026-06-24",
				Description:  "Buy milk",
			},
			want: "2026-06-24 Buy milk",
		},
		{
			name: "contexts are prefixed with @",
			payload: WebhookTodoPostPayload{
				Description: "Buy milk",
				Contexts:    []string{"home", "errands"},
			},
			want: "Buy milk @home @errands",
		},
		{
			name: "projects are prefixed with +",
			payload: WebhookTodoPostPayload{
				Description: "Buy milk",
				Projects:    []string{"groceries"},
			},
			want: "Buy milk +groceries",
		},
		{
			name: "kvs are rendered as key:value sorted by key",
			payload: WebhookTodoPostPayload{
				Description: "Buy milk",
				KVs:         map[string]string{"due": "2026-06-30", "added": "2026-06-24"},
			},
			want: "Buy milk added:2026-06-24 due:2026-06-30",
		},
		{
			name: "all pieces combine with single spaces in order",
			payload: WebhookTodoPostPayload{
				Priority:     "A",
				CreationDate: "2026-06-24",
				Description:  "Write docs",
				Contexts:     []string{"computer"},
				Projects:     []string{"webhook-server"},
				KVs:          map[string]string{"due": "2026-06-30"},
			},
			want: "(A) 2026-06-24 Write docs @computer +webhook-server due:2026-06-30",
		},
		{
			name:    "empty payload yields empty string",
			payload: WebhookTodoPostPayload{},
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatTodo(tt.payload); got != tt.want {
				t.Errorf("formatTodo() = %q, want %q", got, tt.want)
			}
		})
	}
}

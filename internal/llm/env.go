package llm

import "os"

// FromEnv builds a Client, never nil, from PLATYPUS_LLM_BASE_URL (default:
// OpenAI's /v1), PLATYPUS_LLM_API_KEY (without it the client is not Available)
// and PLATYPUS_LLM_MODEL (default: gpt-4o-mini).
func FromEnv() *Client {
	return New(
		os.Getenv("PLATYPUS_LLM_BASE_URL"),
		os.Getenv("PLATYPUS_LLM_API_KEY"),
		os.Getenv("PLATYPUS_LLM_MODEL"),
	)
}

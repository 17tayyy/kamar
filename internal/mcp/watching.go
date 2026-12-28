package mcp

import (
	"encoding/json"
	"slices"
)

// WatchReminder is the line the tools that hand a task over add to what they give back when the session has no
// kamar watch running.
const WatchReminder = "This session has no kamar watch running: start kamar watch with the Monitor tool, with the longest " +
	"timeout it allows and again whenever it times out, so that you hear when its tasks end, wait for the user or stop."

// remindsWatch are the tools after which the session has a task to hear of.
var remindsWatch = []string{"add_task", "start_task", "answer_task", "follow", "investigate_error", "start_issue"}

// remindsWithTask are the tools that hand a task over only sometimes: when their result names it in task.
var remindsWithTask = []string{"answer_pull_decision", "create_issue"}

// reminds says whether the tool, which gave back text, handed a task over to the session.
func reminds(tool, text string) bool {
	if slices.Contains(remindsWatch, tool) {
		return true
	}
	if !slices.Contains(remindsWithTask, tool) {
		return false
	}
	var out struct {
		Task string `json:"task"`
	}
	return json.Unmarshal([]byte(text), &out) == nil && out.Task != ""
}

// withReminder is a tool's result with WatchReminder added, when the tool hands a task over, it did not fail and
// watching says the session has no kamar watch running.
func withReminder(tool string, result map[string]any, watching func() bool) map[string]any {
	content, _ := result["content"].([]map[string]string)
	if watching == nil || result["isError"] == true || len(content) == 0 || !reminds(tool, content[0]["text"]) || watching() {
		return result
	}
	result["content"] = append(content, map[string]string{"type": "text", "text": WatchReminder})
	return result
}

// RemindWatch is answer, kamar's server's answer to request, with WatchReminder added as withReminder adds it, for
// kamar mcp on a connected computer, where kamar watch runs; any other answer is given back as it is.
func RemindWatch(request, answer []byte, watching func() bool) []byte {
	var req struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if json.Unmarshal(request, &req) != nil || req.Method != "tools/call" || !slices.Contains(remindsWatch, req.Params.Name) && !slices.Contains(remindsWithTask, req.Params.Name) {
		return answer
	}
	var res map[string]json.RawMessage
	if json.Unmarshal(answer, &res) != nil || res["result"] == nil {
		return answer
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(res["result"], &result) != nil {
		return answer
	}
	var content []map[string]any
	var isError bool
	if json.Unmarshal(result["content"], &content) != nil || len(content) == 0 || (result["isError"] != nil && json.Unmarshal(result["isError"], &isError) != nil) || isError || watching() {
		return answer
	}
	if text, _ := content[0]["text"].(string); !reminds(req.Params.Name, text) {
		return answer
	}
	content = append(content, map[string]any{"type": "text", "text": WatchReminder})
	result["content"], _ = json.Marshal(content)
	res["result"], _ = json.Marshal(result)
	out, err := json.Marshal(res)
	if err != nil {
		return answer
	}
	return out
}

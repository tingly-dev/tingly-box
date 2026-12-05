package db

// CallsOf returns which of requestIDs are the thread's calls of one of tools
// (its tool_use events), wherever they are in the transcript.
func (s *Store) CallsOf(threadID string, requestIDs, tools []string) ([]string, error) {
	ids := []string{}
	if len(requestIDs) == 0 || len(tools) == 0 {
		return ids, nil
	}
	err := s.db.Model(&ThreadEvent{}).Where("thread_id = ? AND kind = ? AND request_id IN ? AND content IN ?", threadID, EvToolUse, requestIDs, tools).
		Pluck("request_id", &ids).Error
	return ids, err
}

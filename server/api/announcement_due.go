package api

import "github.com/knotia-project/knotia/server/model"

func (s *Server) announcedScheduled() map[string]bool {
	s.announcedMu.Lock()
	defer s.announcedMu.Unlock()
	if s.announcedSched == nil {
		s.announcedSched = make(map[string]bool)
		return nil
	}
	out := make(map[string]bool, len(s.announcedSched))
	for id := range s.announcedSched {
		out[id] = true
	}
	return out
}

func (s *Server) markAnnouncementsAnnounced(items []model.Announcement) {
	s.announcedMu.Lock()
	defer s.announcedMu.Unlock()
	if s.announcedSched == nil {
		s.announcedSched = make(map[string]bool)
	}
	for _, a := range items {
		s.announcedSched[a.ID] = true
	}
}

func (s *Server) forgetAnnouncementAnnounced(id string) {
	s.announcedMu.Lock()
	defer s.announcedMu.Unlock()
	delete(s.announcedSched, id)
}

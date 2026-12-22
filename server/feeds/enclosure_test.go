package feeds

import "testing"

func TestParseMediaEnclosures(t *testing.T) {
	rss := `<?xml version="1.0"?>
<rss version="2.0"><channel><title>Podcast</title><link>https://example.com/</link>
<item>
  <title>Episode 1</title><guid>ep-1</guid>
  <description>Audio episode</description>
  <enclosure url="/media/ep1.mp3" type="audio/mpeg" length="123" />
  <enclosure url="https://cdn.example.com/cover.jpg" type="application/octet-stream" />
</item>
<item>
  <title>Video entry</title><guid>ep-2</guid>
  <description>Clip</description>
  <enclosure url="https://cdn.example.com/clip.mp4" type="video/mp4" />
  <enclosure url="https://cdn.example.com/doc.pdf" type="application/pdf" />
</item>
</channel></rss>`
	parsed, err := Parse([]byte(rss), "https://example.com/feed.xml")
	if err != nil {
		t.Fatalf("Parse RSS: %v", err)
	}
	if len(parsed.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(parsed.Items))
	}
	ep := parsed.Items[0]
	if len(ep.Enclosures) != 2 {
		t.Fatalf("ep enclosures = %+v, want 2", ep.Enclosures)
	}
	if ep.Enclosures[0].URL != "https://example.com/media/ep1.mp3" || ep.Enclosures[0].MediaType != "audio/mpeg" {
		t.Errorf("audio enclosure = %+v", ep.Enclosures[0])
	}
	if ep.Enclosures[1].MediaType != "image/jpeg" || ep.Enclosures[1].URL != "https://cdn.example.com/cover.jpg" {
		t.Errorf("inferred image enclosure = %+v", ep.Enclosures[1])
	}
	atts := feedAttachments(ep, "Episode 1")
	if len(atts) != 2 || atts[0].MediaType != "audio/mpeg" || atts[1].MediaType != "image/jpeg" {
		t.Errorf("attachments = %+v", atts)
	}
	if atts[0].Description != "Episode 1" {
		t.Errorf("attachment description = %q", atts[0].Description)
	}

	clip := parsed.Items[1]
	if len(clip.Enclosures) != 1 || clip.Enclosures[0].MediaType != "video/mp4" {
		t.Errorf("non-media enclosure should be ignored: %+v", clip.Enclosures)
	}
	if atts := feedAttachments(clip, "Video entry"); len(atts) != 1 || atts[0].MediaType != "video/mp4" {
		t.Errorf("video attachments = %+v", atts)
	}

	atom := `<?xml version="1.0"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Atom Podcast</title>
  <link rel="alternate" href="https://atom.example/" />
  <entry>
    <id>tag:atom.example,2026:ep-1</id>
    <title>Atom episode</title>
    <updated>2026-12-22T09:00:00Z</updated>
    <summary>Audio</summary>
    <link rel="alternate" href="https://atom.example/ep1" />
    <link rel="enclosure" type="audio/mpeg" href="https://atom.example/ep1.mp3" />
    <link rel="enclosure" type="image/png" href="https://atom.example/ep1.png" />
  </entry>
</feed>`
	atomParsed, err := Parse([]byte(atom), "https://atom.example/feed.xml")
	if err != nil {
		t.Fatalf("Parse Atom: %v", err)
	}
	if len(atomParsed.Items) != 1 {
		t.Fatalf("atom items = %d", len(atomParsed.Items))
	}
	item := atomParsed.Items[0]
	if len(item.Enclosures) != 2 || item.Enclosures[0].MediaType != "audio/mpeg" || item.Enclosures[1].MediaType != "image/png" {
		t.Errorf("atom enclosures = %+v", item.Enclosures)
	}
	if atts := feedAttachments(item, item.Title); len(atts) != 2 || atts[0].URL != "https://atom.example/ep1.mp3" {
		t.Errorf("atom attachments = %+v", atts)
	}
}

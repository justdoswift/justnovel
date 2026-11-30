//! Saved downloads, so a book can be exported again without reading it from
//! the site.
//!
//! The on-disk shape is an index plus one file per book:
//! `<dir>/index.json` holds the summaries, `<dir>/books/<id>.json` one record.
//! Opening the list never deserializes a whole book, and saving a chapter
//! rewrites one record rather than the whole library.

use std::fs;
use std::path::{Path, PathBuf};

use crate::model::{HistoryRecord, HistorySummary};

pub struct History {
    dir: PathBuf,
    index: Vec<HistorySummary>,
    loaded: bool,
    pub load_error: Option<String>,
}

impl History {
    /// Open the history directory, creating it when it is missing.
    pub fn new(dir: impl Into<PathBuf>) -> History {
        let mut history = History {
            dir: dir.into(),
            index: Vec::new(),
            loaded: false,
            load_error: None,
        };
        history.load();
        history
    }

    fn index_file(&self) -> PathBuf {
        self.dir.join("index.json")
    }

    fn book_file(&self, id: &str) -> PathBuf {
        self.dir.join("books").join(format!("{id}.json"))
    }

    /// Read the index, migrating the old single-file history once.
    fn load(&mut self) {
        if self.loaded {
            return;
        }
        self.loaded = true;

        if let Ok(data) = fs::read(self.index_file()) {
            match serde_json::from_slice::<Vec<HistorySummary>>(&data) {
                Ok(index) => self.index = index,
                Err(err) => {
                    self.load_error = Some(err.to_string());
                    self.index = Vec::new();
                }
            }
            return;
        }

        // The old shape was one history.json holding every record with its
        // chapters. Migrate it once, keeping the original as .bak.
        let legacy = self.dir.join("history.json");
        let Ok(data) = fs::read(&legacy) else {
            return;
        };
        let Ok(records) = serde_json::from_slice::<Vec<HistoryRecord>>(&data) else {
            self.load_error = Some("旧版历史记录无法读取。".to_string());
            return;
        };
        for mut record in records {
            if record.id.is_empty() {
                record.id = uuid::Uuid::new_v4().to_string();
            }
            if let Err(err) = self.write_record(&record) {
                self.load_error = Some(err);
                continue;
            }
            self.index.push(record.summary());
        }
        if let Err(err) = self.persist_index() {
            self.load_error = Some(err);
        }
        let _ = fs::rename(&legacy, legacy.with_extension("json.bak"));
    }

    /// The summaries, the most recently updated first.
    pub fn list(&self) -> Vec<HistorySummary> {
        let mut out = self.index.clone();
        out.sort_by_key(|a| std::cmp::Reverse(a.updated_at));
        out
    }

    /// How many records are stored.
    pub fn count(&self) -> usize {
        self.index.len()
    }

    /// One record, chapters included.
    pub fn get(&self, id: &str) -> Option<HistoryRecord> {
        let data = fs::read(self.book_file(id)).ok()?;
        serde_json::from_slice(&data).ok()
    }

    /// Store a record, creating it when it has no ID. A record for a book
    /// already in the history replaces that one, so downloading the same book
    /// twice leaves one entry rather than two.
    pub fn save(&mut self, mut record: HistoryRecord) -> Result<String, String> {
        record.updated_at = chrono::Local::now();
        if record.id.is_empty() {
            record.id = self.id_for(&record.source_url);
        }
        if record.created_at.timestamp() == 0 {
            record.created_at = record.updated_at;
        }

        self.write_record(&record)?;

        let summary = record.summary();
        if let Some(slot) = self.index.iter_mut().find(|s| s.id == record.id) {
            *slot = summary;
        } else {
            self.index.push(summary);
        }
        self.persist_index()?;
        Ok(record.id)
    }

    /// The ID of the record for a book: the one already stored for that
    /// address, or a new one.
    fn id_for(&self, source_url: &str) -> String {
        if !source_url.is_empty() {
            if let Some(summary) = self.index.iter().find(|s| s.source_url == source_url) {
                return summary.id.clone();
            }
        }
        uuid::Uuid::new_v4().to_string()
    }

    /// Record where a record was last written.
    pub fn mark_exported(&mut self, id: &str, file_name: &str) {
        if id.is_empty() {
            return;
        }
        let now = chrono::Local::now();
        if let Some(summary) = self.index.iter_mut().find(|s| s.id == id) {
            summary.last_exported = Some(now);
            summary.export_name = file_name.to_string();
            summary.updated_at = now;
        }
        if let Some(mut record) = self.get(id) {
            record.last_exported = Some(now);
            record.export_name = file_name.to_string();
            record.updated_at = now;
            let _ = self.write_record(&record);
        }
        let _ = self.persist_index();
    }

    /// Remove a record and its file.
    pub fn delete(&mut self, id: &str) -> Result<(), String> {
        self.index.retain(|summary| summary.id != id);
        match fs::remove_file(self.book_file(id)) {
            Ok(()) => {}
            Err(err) if err.kind() == std::io::ErrorKind::NotFound => {}
            Err(err) => return Err(err.to_string()),
        }
        self.persist_index()
    }

    fn write_record(&self, record: &HistoryRecord) -> Result<(), String> {
        let dir = self.dir.join("books");
        fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
        let data = serde_json::to_vec(record).map_err(|e| e.to_string())?;
        write_file_atomic(&self.book_file(&record.id), &data)
    }

    fn persist_index(&self) -> Result<(), String> {
        fs::create_dir_all(&self.dir).map_err(|e| e.to_string())?;
        let data = serde_json::to_vec(&self.index).map_err(|e| e.to_string())?;
        write_file_atomic(&self.index_file(), &data)
    }
}

/// Replace a file in one step, so a crash mid-write cannot leave a
/// half-written history behind.
fn write_file_atomic(path: &Path, data: &[u8]) -> Result<(), String> {
    if let Some(dir) = path.parent() {
        fs::create_dir_all(dir).map_err(|e| e.to_string())?;
    }
    let temp = path.with_extension("tmp");
    fs::write(&temp, data).map_err(|e| e.to_string())?;
    fs::rename(&temp, path).map_err(|e| e.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{Chapter, ExportSettings};
    use chrono::Local;

    fn temp_dir(name: &str) -> PathBuf {
        let dir =
            std::env::temp_dir().join(format!("justnovel-history-{name}-{}", uuid::Uuid::new_v4()));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn record(url: &str) -> HistoryRecord {
        HistoryRecord {
            id: String::new(),
            created_at: Local::now(),
            updated_at: Local::now(),
            last_exported: None,
            export_name: String::new(),
            title: "书".into(),
            author: "作者".into(),
            source_url: url.into(),
            total_chapters: 2,
            settings: ExportSettings {
                title: "书".into(),
                author: "作者".into(),
                total: 2,
                ..ExportSettings::default()
            },
            chapters: vec![Chapter {
                title: "一".into(),
                plain_text: "正文".into(),
                order: 1,
            }],
        }
    }

    #[test]
    fn saving_the_same_address_twice_updates_one_record() {
        let dir = temp_dir("dedupe");
        let mut history = History::new(&dir);
        let first = history.save(record("https://example.com/book/1")).unwrap();
        let second = history.save(record("https://example.com/book/1")).unwrap();
        assert_eq!(first, second);
        assert_eq!(history.count(), 1);
        assert!(history.get(&second).is_some());
        fs::remove_dir_all(dir).ok();
    }

    #[test]
    fn a_list_reads_the_index_only() {
        let dir = temp_dir("list");
        let mut history = History::new(&dir);
        history.save(record("https://example.com/book/2")).unwrap();
        let reopened = History::new(&dir);
        assert_eq!(reopened.count(), 1);
        assert_eq!(reopened.list()[0].downloaded, 1);
        fs::remove_dir_all(dir).ok();
    }

    #[test]
    fn deletion_removes_the_record_file() {
        let dir = temp_dir("delete");
        let mut history = History::new(&dir);
        let id = history.save(record("https://example.com/book/3")).unwrap();
        history.delete(&id).unwrap();
        assert_eq!(history.count(), 0);
        assert!(history.get(&id).is_none());
        fs::remove_dir_all(dir).ok();
    }
}

//! LRU cache for mediafiles, mirroring `cache.py` (LRUCache with a capacity
//! of 20 entries).

use std::collections::HashMap;

pub struct MediaCache {
    capacity: usize,
    /// Insertion/access order, oldest first.
    order: Vec<i32>,
    entries: HashMap<i32, (Vec<u8>, String)>,
}

impl MediaCache {
    pub fn new(capacity: usize) -> Self {
        MediaCache {
            capacity,
            order: Vec::new(),
            entries: HashMap::new(),
        }
    }

    #[allow(dead_code)] // mirrors the Python API
    pub fn has_media_id(&self, media_id: i32) -> bool {
        self.entries.contains_key(&media_id)
    }

    pub fn get_media(&mut self, media_id: i32) -> Option<(Vec<u8>, String)> {
        let value = self.entries.get(&media_id)?.clone();
        // Move to the end (most recently used).
        if let Some(pos) = self.order.iter().position(|id| *id == media_id) {
            self.order.remove(pos);
        }
        self.order.push(media_id);
        Some(value)
    }

    pub fn set_media(&mut self, media_id: i32, media: (Vec<u8>, String)) {
        if let Some(pos) = self.order.iter().position(|id| *id == media_id) {
            self.order.remove(pos);
        }
        self.order.push(media_id);
        self.entries.insert(media_id, media);
        while self.order.len() > self.capacity {
            if let Some(oldest) = self.order.first().copied() {
                self.order.remove(0);
                self.entries.remove(&oldest);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::MediaCache;

    #[test]
    fn evicts_least_recently_used() {
        let mut cache = MediaCache::new(2);
        cache.set_media(1, (b"a".to_vec(), "text/plain".into()));
        cache.set_media(2, (b"b".to_vec(), "text/plain".into()));
        // Touch 1 so that 2 becomes the least recently used entry.
        assert_eq!(cache.get_media(1).unwrap().0, b"a");
        cache.set_media(3, (b"c".to_vec(), "text/plain".into()));
        assert!(!cache.has_media_id(2));
        assert!(cache.has_media_id(1));
        assert!(cache.has_media_id(3));
    }
}

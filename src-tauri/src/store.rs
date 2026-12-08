use std::{fs, path::PathBuf};

use crate::models::{Profile, Settings};

pub struct Store {
    pub dir: PathBuf,
    pub profiles: Vec<Profile>,
    pub settings: Settings,
}

fn read_json<T: serde::de::DeserializeOwned + Default>(path: PathBuf) -> T {
    fs::read_to_string(&path)
        .ok()
        .and_then(|s| serde_json::from_str(&s).ok())
        .unwrap_or_default()
}

fn write_json<T: serde::Serialize>(path: PathBuf, value: &T) {
    if let Ok(text) = serde_json::to_string_pretty(value) {
        let _ = fs::write(path, text);
    }
}

impl Store {
    pub fn load(dir: PathBuf) -> Self {
        let _ = fs::create_dir_all(&dir);
        let profiles = read_json(dir.join("profiles.json"));
        let settings = read_json(dir.join("settings.json"));
        Self {
            dir,
            profiles,
            settings,
        }
    }

    pub fn save_profiles(&self) {
        write_json(self.dir.join("profiles.json"), &self.profiles);
    }

    pub fn save_settings(&self) {
        write_json(self.dir.join("settings.json"), &self.settings);
    }

    pub fn engines_dir(&self) -> PathBuf {
        self.dir.join("engines")
    }
}

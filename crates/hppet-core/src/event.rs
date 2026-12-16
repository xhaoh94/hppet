use serde::Serialize;

/// 后台任务推送给 UI 的事件；各平台 UI 层通过 `EventSink` 转成自己的事件机制。
#[derive(Clone, Debug)]
pub enum CoreEvent {
    /// 内核输出的一行日志
    EngineLog(String),
    /// 桌面更新下载进度
    UpdateProgress(UpdateProgress),
}

#[derive(Serialize, Clone, Debug, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct UpdateProgress {
    pub downloaded: u64,
    pub total: u64,
}

pub trait EventSink: Send + Sync {
    fn emit(&self, event: CoreEvent);
}

/// 空实现：单测或不需要事件回调的场景使用。
pub struct NoopEventSink;

impl EventSink for NoopEventSink {
    fn emit(&self, _event: CoreEvent) {}
}

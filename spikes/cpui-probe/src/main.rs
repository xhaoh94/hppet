use cpui_desktop::{Acquired, SingleInstance};
use cpui_probe::app::{ProbeApp, main_options};
use cpui_probe::theme::ACCENT_PRESETS;

fn main() -> Result<(), cpui::Error> {
    let (instance, instance_status) = match SingleInstance::acquire("com.ylk.hppet.spike") {
        Ok(Acquired::Held(instance)) => {
            (Some(instance), "持有中（com.ylk.hppet.spike）".to_string())
        }
        // 已有实例：参数已转发给运行中的窗口，本进程直接退出
        Ok(Acquired::Forwarded) => return Ok(()),
        Err(error) => (None, format!("不可用（继续运行）：{error}")),
    };
    let accent = ACCENT_PRESETS[0].1;
    cpui::run(
        main_options(accent),
        ProbeApp::new(instance, instance_status),
    )
}

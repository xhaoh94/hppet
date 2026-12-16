//! 离屏基准：测量 PeerTable 列表在 36 / 5000 节点下的声明 + 布局 + CPU 渲染耗时。

use std::time::Instant;

use cpui::{App, Context, Offscreen, Theme, Ui};
use cpui_probe::peer_table::PeerTableState;

struct Bench {
    table: PeerTableState,
    rows: usize,
    frame: u64,
}

impl App for Bench {
    fn ui(&mut self, ui: &mut Ui<'_>) {
        self.frame += 1;
        // 每帧改变选中行与标题，强制重绘可见列表区域
        self.table.selected = Some(((self.frame as usize) % self.rows + 1) as u32);
        ui.column().fill().p(16).gap(8).children(|ui| {
            ui.heading(format_args!("PeerTable 性能基准 · 第 {} 帧", self.frame));
            self.table.ui(ui);
        });
    }
}

fn bench(rows: usize, frames: usize) -> f64 {
    let mut table = PeerTableState::new();
    table.stress_mode = rows > 36;
    let mut app = Bench {
        table,
        rows,
        frame: 0,
    };
    let mut ctx = Context::new(Theme::dark());
    let mut target = Offscreen::new(1120.0, 720.0, 1.0).expect("创建离屏目标失败");
    for _ in 0..5 {
        let _ = ctx.frame(&mut target, &mut app);
    }
    let start = Instant::now();
    for _ in 0..frames {
        let _ = ctx.frame(&mut target, &mut app);
    }
    start.elapsed().as_secs_f64() * 1000.0 / frames as f64
}

fn main() {
    for rows in [36usize, 5000] {
        let ms = bench(rows, 60);
        println!("rows={rows:5}  avg_frame={ms:.3} ms  (declare+layout+CPU paint, 1120x720, 1x scale)");
    }
}

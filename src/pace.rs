//! The pace a run keeps between chapter requests: one spacing shared by its
//! workers, stretched when a site says it is being read too fast and eased
//! back as requests keep succeeding.
//!
//! Parallel workers still start requests one at a time, `gap` apart, so the
//! site sees the same rhythm it would from a single reader; the workers only
//! overlap the waiting with reading the answers.

use std::collections::BTreeMap;
use std::sync::Mutex;
use std::time::{Duration, Instant};

/// How fast a run reads a site.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Speed {
    /// The spacing the site's own entry asks for, adapting inside that range.
    #[default]
    Standard,
    /// A much shorter spacing that backs off as soon as the site complains.
    Fast,
}

impl Speed {
    pub fn label(self) -> &'static str {
        match self {
            Speed::Standard => "标准",
            Speed::Fast => "较快",
        }
    }

    /// The name it is stored under.
    pub fn stored(self) -> &'static str {
        match self {
            Speed::Standard => "standard",
            Speed::Fast => "fast",
        }
    }

    pub fn from_stored(value: &str) -> Speed {
        if value == "fast" { Speed::Fast } else { Speed::Standard }
    }

    /// The range the gap may adapt within, and where it starts.
    pub fn spacing(self, site_min: Duration, site_max: Duration) -> (Duration, Duration, Duration) {
        match self {
            Speed::Standard => (site_min, site_max, site_min + (site_max - site_min) / 2),
            // Half the site's own floor, never below 700 ms. 69shuba refuses a
            // run that starts at a shorter spacing, and a refusal costs more
            // than the time it saves.
            Speed::Fast => {
                let floor = (site_min / 2).max(Duration::from_millis(700)).min(site_max);
                (floor, site_max, (floor * 2).min(site_max))
            }
        }
    }
}

/// The spacing between request starts, shared by a run's workers.
pub struct Pacer {
    inner: Mutex<Pace>,
}

struct Pace {
    next: Instant,
    gap: Duration,
    floor: Duration,
    ceiling: Duration,
    settled: u32,
}

/// Request starts between two easings of the gap.
const SETTLED_RUN: u32 = 5;

impl Pacer {
    pub fn new(floor: Duration, ceiling: Duration, gap: Duration) -> Pacer {
        let floor = floor.min(ceiling);
        Pacer {
            inner: Mutex::new(Pace {
                next: Instant::now(),
                gap: gap.clamp(floor, ceiling),
                floor,
                ceiling,
                settled: 0,
            }),
        }
    }

    /// The gap between request starts now.
    pub fn gap(&self) -> Duration {
        self.lock().gap
    }

    /// Wait for this worker's turn to request. False when the run was stopped
    /// while waiting.
    pub fn acquire(&self, cancelled: &dyn Fn() -> bool) -> bool {
        let wait = {
            let mut pace = self.lock();
            let now = Instant::now();
            let at = pace.next.max(now);
            pace.next = at + pace.gap;
            at.saturating_duration_since(now)
        };
        sleep_cancellable(wait, cancelled)
    }

    /// The site refused the request as too fast: double the gap and hold the
    /// next start back by the new one.
    pub fn throttled(&self) {
        let mut pace = self.lock();
        pace.gap = (pace.gap * 2).min(pace.ceiling);
        pace.settled = 0;
        pace.next = Instant::now() + pace.gap;
    }

    /// A request came back unhurried: after a run of them, give some back.
    pub fn settled(&self) {
        let mut pace = self.lock();
        pace.settled += 1;
        if pace.settled < SETTLED_RUN {
            return;
        }
        pace.settled = 0;
        let step = (pace.gap / 8).max(Duration::from_millis(20));
        pace.gap = pace.gap.saturating_sub(step).max(pace.floor);
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Pace> {
        self.inner.lock().unwrap_or_else(|err| err.into_inner())
    }
}

fn sleep_cancellable(duration: Duration, cancelled: &dyn Fn() -> bool) -> bool {
    let started = Instant::now();
    while started.elapsed() < duration {
        if cancelled() {
            return false;
        }
        std::thread::sleep((duration - started.elapsed()).min(Duration::from_millis(50)));
    }
    !cancelled()
}

/// Hands back what parallel fetches produce in index order, holding the ones
/// that arrive early.
pub struct InOrder<T> {
    want: usize,
    held: BTreeMap<usize, T>,
}

impl<T> InOrder<T> {
    pub fn new(want: usize) -> InOrder<T> {
        InOrder {
            want,
            held: BTreeMap::new(),
        }
    }

    /// The next index that would be handed back.
    pub fn want(&self) -> usize {
        self.want
    }

    /// Take one result, returning the run that is now contiguous, in order.
    pub fn give(&mut self, index: usize, value: T) -> Vec<(usize, T)> {
        let mut out = Vec::new();
        if index < self.want {
            return out;
        }
        if index > self.want {
            self.held.insert(index, value);
            return out;
        }
        out.push((index, value));
        self.want += 1;
        while let Some(value) = self.held.remove(&self.want) {
            out.push((self.want, value));
            self.want += 1;
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_refusal_doubles_the_gap_up_to_the_ceiling() {
        let pacer = Pacer::new(
            Duration::from_millis(200),
            Duration::from_secs(3),
            Duration::from_millis(400),
        );
        pacer.throttled();
        assert_eq!(pacer.gap(), Duration::from_millis(800));
        pacer.throttled();
        pacer.throttled();
        pacer.throttled();
        assert_eq!(pacer.gap(), Duration::from_secs(3), "capped at the site's own maximum");
    }

    #[test]
    fn the_gap_eases_back_after_a_run_of_successes() {
        let pacer = Pacer::new(
            Duration::from_millis(300),
            Duration::from_secs(3),
            Duration::from_secs(2),
        );
        for _ in 0..SETTLED_RUN - 1 {
            pacer.settled();
        }
        assert_eq!(pacer.gap(), Duration::from_secs(2), "one short of a run");
        pacer.settled();
        assert!(pacer.gap() < Duration::from_secs(2));
        for _ in 0..100 {
            for _ in 0..SETTLED_RUN {
                pacer.settled();
            }
        }
        assert_eq!(pacer.gap(), Duration::from_millis(300), "never below the floor");
    }

    #[test]
    fn results_arrive_in_index_order_however_they_finish() {
        let mut order = InOrder::new(3);
        assert!(order.give(5, "e").is_empty(), "held until 3 arrives");
        assert!(order.give(4, "d").is_empty());
        let run = order.give(3, "c");
        assert_eq!(run, vec![(3, "c"), (4, "d"), (5, "e")]);
        assert_eq!(order.want(), 6);
        assert!(
            order.give(3, "again").is_empty(),
            "an index already handed back is dropped"
        );
    }

    #[test]
    fn the_fast_speed_stays_slower_than_the_site_allows() {
        // 69shuba asks for 1.5-3 s. Half of that, 750 ms, is slow enough that
        // the run is not refused on its first requests.
        let (floor, ceiling, start) =
            Speed::Fast.spacing(Duration::from_millis(1500), Duration::from_secs(3));
        assert_eq!(floor, Duration::from_millis(750));
        assert_eq!(ceiling, Duration::from_secs(3));
        assert_eq!(start, Duration::from_millis(1500));

        // A site with a short gap still keeps a human pace, without asking
        // for more than the site's own maximum.
        let (floor, ceiling, start) =
            Speed::Fast.spacing(Duration::from_millis(300), Duration::from_millis(700));
        assert_eq!(floor, Duration::from_millis(700));
        assert_eq!(ceiling, Duration::from_millis(700));
        assert_eq!(start, Duration::from_millis(700));
    }

    #[test]
    fn the_standard_speed_stays_inside_the_site_range() {
        let (floor, ceiling, start) =
            Speed::Standard.spacing(Duration::from_millis(1500), Duration::from_secs(3));
        assert_eq!(floor, Duration::from_millis(1500));
        assert_eq!(ceiling, Duration::from_secs(3));
        assert_eq!(start, Duration::from_millis(2250));
    }
}

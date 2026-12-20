// Local minutes since midnight, Monday first. 1440 is the end of the day.
export const SCHEDULE = "agent-usage.forecastSchedule";
export const DEFAULT_WEEK = Array.from({ length: 7 }, () => [[480, 1440]]);

export function validWeek(week) {
  return Array.isArray(week) && week.length === 7 && week.every(day =>
    Array.isArray(day) && day.every((pair, i) => Array.isArray(pair) && pair.length === 2 &&
      pair.every(Number.isInteger) && pair[0] >= (i ? day[i - 1][1] : 0) &&
      pair[0] < pair[1] && pair[1] <= 1440)) && week.some(day => day.length);
}

export function readSchedule(shared) {
  const week = shared(SCHEDULE);
  return validWeek(week) ? week : null;
}

// A day for the initial projection and daily budget is an average active day.
export function averageMinutes(week) {
  const active = week.filter(day => day.length);
  return active.reduce((sum, day) => day.reduce((n, [a, b]) => n + b - a, sum), 0) / active.length;
}

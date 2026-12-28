// The clock of Docker Desktop steps back by about 100 ms every few seconds. Vue
// compares the time of an event with the time its handler was attached and would
// ignore a click that falls into such a step. This clock never goes back.
const start = Date.now()
Date.now = () => start + Math.floor(performance.now())

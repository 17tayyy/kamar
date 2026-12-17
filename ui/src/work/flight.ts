// oneInFlight asks get for a key with one request in flight per key. Who asks while one is in flight gets the answer
// of a single request made once it ends, however many ask; with fresh false, they get the answer of the one in flight.
export function oneInFlight<T>(get: (key: string) => Promise<T>): (key: string, fresh?: boolean) => Promise<T> {
  type Flight = { done: Promise<T>; again?: Promise<T> };
  const flights = new Map<string, Flight>();
  const start = (key: string): Promise<T> => {
    const flight: Flight = { done: get(key) };
    flights.set(key, flight);
    const end = () => {
      if (flights.get(key) === flight) flights.delete(key);
    };
    flight.done.then(end, end);
    return flight.done;
  };
  return (key, fresh = true) => {
    const flight = flights.get(key);
    if (!flight) return start(key);
    if (!fresh) return flight.done;
    flight.again ??= flight.done.then(
      () => start(key),
      () => start(key),
    );
    return flight.again;
  };
}

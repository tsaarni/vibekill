// The entry point of the web app.

export function load(url: string): void {
  try {
    fetch(url);
  } catch (err) {}
}

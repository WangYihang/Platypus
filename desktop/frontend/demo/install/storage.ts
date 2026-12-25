// The page keeps nothing: a reload starts again, and a frame without storage is enough.

class MemoryStorage implements Storage {
    private readonly items = new Map<string, string>();
    get length() {
        return this.items.size;
    }
    key = (index: number) => [...this.items.keys()][index] ?? null;
    getItem = (key: string) => this.items.get(key) ?? null;
    setItem = (key: string, value: string) => void this.items.set(key, String(value));
    removeItem = (key: string) => void this.items.delete(key);
    clear = () => this.items.clear();
}

for (const name of ["localStorage", "sessionStorage"]) {
    Object.defineProperty(window, name, { value: new MemoryStorage(), configurable: true });
}

export {};

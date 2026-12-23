import { KeyboardSensor, PointerSensor, useSensor, useSensors } from "@dnd-kit/core";
import { sortableKeyboardCoordinates } from "@dnd-kit/sortable";

// The sensors for drag and drop. The distance keeps a click from starting a drag.
export const DEFAULT_DRAG_DISTANCE_PX = 6;

export function useDragSensors(distance = DEFAULT_DRAG_DISTANCE_PX) {
    return useSensors(
        useSensor(PointerSensor, { activationConstraint: { distance } }),
    );
}

// useSortSensors is for a list whose order the user changes: also with the
// keyboard, by Space on the handle and the arrow keys.
export function useSortSensors() {
    return useSensors(
        useSensor(PointerSensor, { activationConstraint: { distance: DEFAULT_DRAG_DISTANCE_PX } }),
        useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
    );
}

// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

interface Shape {
    function area() external view returns (int256);
}

contract Sq is Shape {
    int256 s;

    constructor(int256 _s) {
        s = _s;
    }

    function area() external view returns (int256) {
        return s * s;
    }
}

contract Rect is Shape {
    int256 w;
    int256 h;

    constructor(int256 _w, int256 _h) {
        w = _w;
        h = _h;
    }

    function area() external view returns (int256) {
        return w * h;
    }
}

contract Made {
    function total(Shape s) internal view returns (int256) {
        return s.area();
    }

    function use() internal returns (int256) {
        return total(new Sq(2)) + total(new Rect(1, 2));
    }
}

contract Only {
    function total(Shape s) internal view returns (int256) {
        return s.area();
    }

    function use() internal returns (int256) {
        return total(new Sq(2));
    }
}

contract Given {
    function total(Shape s) internal view returns (int256) {
        return s.area();
    }

    function use(Shape given) external returns (int256) {
        return total(new Sq(2)) + total(given);
    }
}

// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

contract Gate {
    bool public open;
    uint256 public max;
    uint256 public slots;
    uint256 public calls;

    modifier counted() {
        _;
        calls += 1;
    }

    function fill(uint256[] calldata xs) external counted returns (uint256) {
        if (!open) {
            return 0;
        }
        uint256 n = 0;
        for (uint256 i = 0; i < xs.length; i++) {
            if (xs[i] == 0) {
                revert("zero");
            }
            n += xs[i];
        }
        if (n > max) {
            slots = max;
        } else {
            slots = n;
        }
        return n;
    }
}

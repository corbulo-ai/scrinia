// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

library M {
    function max(uint256 a, uint256 b) internal pure returns (uint256) {
        return a > b ? a : b;
    }

    function max(uint256[] memory xs) internal pure returns (uint256 m) {
        for (uint256 i = 0; i < xs.length; i++) {
            if (xs[i] > m) {
                m = xs[i];
            }
        }
    }

    function apply(function(uint256) internal pure returns (uint256) f, uint256 x) internal pure returns (uint256) {
        return f(x);
    }

    function hidden(uint256 a) private pure returns (uint256) {
        return a;
    }
}

interface I {
    function get() external view returns (uint256);
}
